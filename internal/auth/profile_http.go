package auth

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

// The routes of the profile (#864):
//
//	GET    /api/account/profile             the own profile
//	PATCH  /api/account/profile             change the own names and email (a changed email needs a recent proof of the password)
//	GET    /api/account/picture             the own picture (404 when none)
//	PUT    /api/account/picture             set the own picture ({"data": base64 of a PNG or JPEG})
//	DELETE /api/account/picture             remove the own picture
//	GET    /api/users/{username}/profile    another account's profile (users.manage)
//	PATCH  /api/users/{username}/profile    change another account's names and email (users.manage, step-up)
//	GET    /api/users/{username}/picture    another account's picture (users.manage)
//	DELETE /api/users/{username}/picture    remove another account's picture (users.manage, step-up)
func profileRoutes(s *Service) []Route {
	users := func(h http.HandlerFunc) http.Handler { return RequirePermission(PermUsersManage, h) }
	usersJSON := func(h http.HandlerFunc) http.Handler {
		return RequirePermission(PermUsersManage, s.RequireStepUp(RequireJSON(h)))
	}
	return []Route{
		{"GET /api/account/profile", http.HandlerFunc(s.handleOwnProfile)},
		{"PATCH /api/account/profile", RequireJSON(http.HandlerFunc(s.handleOwnProfileChange))},
		{"GET /api/account/picture", http.HandlerFunc(s.handleOwnPicture)},
		{"PUT /api/account/picture", RequireJSON(http.HandlerFunc(s.handleSetPicture))},
		{"DELETE /api/account/picture", RequireJSON(http.HandlerFunc(s.handleOwnPictureRemove))},
		{"GET /api/users/{username}/profile", users(s.handleUserProfile)},
		{"PATCH /api/users/{username}/profile", usersJSON(s.handleUserProfileChange)},
		{"GET /api/users/{username}/picture", users(s.handleUserPicture)},
		{"DELETE /api/users/{username}/picture", usersJSON(s.handleUserPictureRemove)},
	}
}

func (s *Service) handleOwnProfile(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	p, err := s.Profile(r.Context(), user)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Service) changeProfile(w http.ResponseWriter, r *http.Request, target User, req ProfileChange) {
	by, _ := UserFrom(r.Context())
	p, err := s.UpdateProfile(r.Context(), by, target, req)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// handleOwnProfileChange changes the names freely, but a changed email address
// asks for a recent proof of the password, like the other actions that change
// how an account is reached (docs/authentication.md, "User profile").
func (s *Service) handleOwnProfileChange(w http.ResponseWriter, r *http.Request) {
	var req ProfileChange
	if !readJSON(w, r, &req) {
		return
	}
	user, _ := UserFrom(r.Context())
	if req.Email != nil {
		cur, err := s.Profile(r.Context(), user)
		if err != nil {
			s.fail(w, err)
			return
		}
		if strings.TrimSpace(*req.Email) != cur.Email {
			proved := false
			s.RequireStepUp(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { proved = true })).ServeHTTP(w, r)
			if !proved {
				return
			}
		}
	}
	s.changeProfile(w, r, user, req)
}

func (s *Service) handleUserProfile(w http.ResponseWriter, r *http.Request) {
	target, err := s.userByName(r.Context(), r.PathValue("username"))
	if err != nil {
		s.fail(w, err)
		return
	}
	p, err := s.Profile(r.Context(), target)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Service) handleUserProfileChange(w http.ResponseWriter, r *http.Request) {
	target, err := s.userByName(r.Context(), r.PathValue("username"))
	if err != nil {
		s.fail(w, err)
		return
	}
	var req ProfileChange
	if !readJSON(w, r, &req) {
		return
	}
	s.changeProfile(w, r, target, req)
}

func (s *Service) servePicture(w http.ResponseWriter, r *http.Request, target User) {
	by, _ := UserFrom(r.Context())
	data, kind, err := s.Picture(r.Context(), by, target)
	if errors.Is(err, ErrNoPicture) {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	// Served as the one type that was checked, never sniffed, and never run.
	w.Header().Set("Content-Type", kind)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "private, max-age=0, must-revalidate")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data)
}

func (s *Service) handleOwnPicture(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	s.servePicture(w, r, user)
}

func (s *Service) handleUserPicture(w http.ResponseWriter, r *http.Request) {
	target, err := s.userByName(r.Context(), r.PathValue("username"))
	if err != nil {
		s.fail(w, err)
		return
	}
	s.servePicture(w, r, target)
}

func (s *Service) handleSetPicture(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Data string `json:"data"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPictureBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			s.fail(w, inputErr("picture_too_large", "the picture is too large", "max_kb", MaxPictureBytes>>10))
			return
		}
		writeErrorCode(w, http.StatusBadRequest, "invalid JSON body", codeInvalidJSON)
		return
	}
	data, err := decodePictureBody(req.Data)
	if err != nil {
		s.fail(w, err)
		return
	}
	user, _ := UserFrom(r.Context())
	p, err := s.SetPicture(r.Context(), user, data)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Service) removePictureOf(w http.ResponseWriter, r *http.Request, target User) {
	var req struct{}
	if !readJSON(w, r, &req) {
		return
	}
	by, _ := UserFrom(r.Context())
	if err := s.RemovePicture(r.Context(), by, target); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleOwnPictureRemove(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	s.removePictureOf(w, r, user)
}

func (s *Service) handleUserPictureRemove(w http.ResponseWriter, r *http.Request) {
	target, err := s.userByName(r.Context(), r.PathValue("username"))
	if err != nil {
		s.fail(w, err)
		return
	}
	s.removePictureOf(w, r, target)
}
