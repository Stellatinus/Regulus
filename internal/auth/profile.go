package auth

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"net/mail"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The profile of an account (#864): names, an email address and a picture,
// for oneself and, with users.manage, for another account (the names and the
// email; a picture can be removed but not set by someone else).

// Audit events of a profile. The values are never written to the log (an
// address is personal data): only which fields changed.
const (
	EventProfileChanged = "user_profile_changed"
	EventPictureChanged = "user_picture_changed"
	EventPictureRemoved = "user_picture_removed"
)

// ErrNoPicture is returned when the account has no picture.
var ErrNoPicture = errors.New("this account has no picture")

// Limits of a profile.
const (
	MaxNameRunes    = 80
	MaxEmailLen     = 254
	MaxPictureBytes = 256 << 10
	MaxPictureSide  = 1024
	minPictureSide  = 16
	maxPictureBody  = 400 << 10 // the base64 of a full-size picture, with its JSON
)

// ProfileChange says what to change; a nil field is left as it is.
type ProfileChange struct {
	FirstName *string `json:"first_name"`
	LastName  *string `json:"last_name"`
	Email     *string `json:"email"`
}

func cleanName(code, v string) (string, error) {
	v = strings.TrimSpace(v)
	if utf8.RuneCountInString(v) > MaxNameRunes {
		return "", inputErr(code, "the name is too long", "max", MaxNameRunes)
	}
	for _, r := range v {
		if unicode.IsControl(r) {
			return "", inputErr(code, "the name has a control character", "max", MaxNameRunes)
		}
	}
	return v, nil
}

// cleanEmail accepts an empty address (it removes it) or a plain address.
func cleanEmail(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	a, err := mail.ParseAddress(v)
	if err != nil || a.Name != "" || a.Address != v || len(v) > MaxEmailLen || !strings.Contains(a.Address[strings.LastIndex(a.Address, "@"):], ".") {
		return "", inputErr("profile_email_invalid", "this is not an email address")
	}
	return v, nil
}

// Profile returns an account's profile.
func (s *Service) Profile(ctx context.Context, user User) (Profile, error) {
	return s.store.profile(ctx, user.ID)
}

// UpdateProfile changes the names and the email of target. by is the person who
// asks: the account itself, or someone with users.manage (checked by the HTTP
// layer; here only the rule that anyone else needs it again).
func (s *Service) UpdateProfile(ctx context.Context, by, target User, c ProfileChange) (Profile, error) {
	if by.ID != target.ID && !by.Can(PermUsersManage) {
		return Profile{}, ErrForbidden
	}
	cur, err := s.store.profile(ctx, target.ID)
	if err != nil {
		return Profile{}, err
	}
	next := cur
	var changed []string
	if c.FirstName != nil {
		v, err := cleanName("profile_name_invalid", *c.FirstName)
		if err != nil {
			return Profile{}, err
		}
		if v != cur.FirstName {
			next.FirstName = v
			changed = append(changed, "first_name")
		}
	}
	if c.LastName != nil {
		v, err := cleanName("profile_name_invalid", *c.LastName)
		if err != nil {
			return Profile{}, err
		}
		if v != cur.LastName {
			next.LastName = v
			changed = append(changed, "last_name")
		}
	}
	if c.Email != nil {
		v, err := cleanEmail(*c.Email)
		if err != nil {
			return Profile{}, err
		}
		if v != cur.Email {
			next.Email = v
			changed = append(changed, "email")
		}
	}
	if len(changed) == 0 {
		return cur, nil
	}
	if err := s.store.saveProfile(ctx, target.ID, next, s.now()); err != nil {
		return Profile{}, err
	}
	s.audit(ctx, by.Username, EventProfileChanged, target.Username, strings.Join(changed, ","))
	return s.store.profile(ctx, target.ID)
}

// SetPicture stores a picture for the account itself after checking it really
// is a PNG or a JPEG of a reasonable size: the bytes are decoded, so a file
// that only claims to be an image (an SVG with a script, a page) is refused.
func (s *Service) SetPicture(ctx context.Context, user User, data []byte) (Profile, error) {
	kind, err := checkPicture(data)
	if err != nil {
		return Profile{}, err
	}
	if err := s.store.savePicture(ctx, user.ID, data, kind, s.now()); err != nil {
		return Profile{}, err
	}
	s.audit(ctx, user.Username, EventPictureChanged, user.Username, "")
	return s.store.profile(ctx, user.ID)
}

// RemovePicture deletes an account's picture. The account itself may, and so
// may someone with users.manage (a picture that should not be there).
func (s *Service) RemovePicture(ctx context.Context, by, target User) error {
	if by.ID != target.ID && !by.Can(PermUsersManage) {
		return ErrForbidden
	}
	had, err := s.store.removePicture(ctx, target.ID, s.now())
	if err != nil {
		return err
	}
	if had {
		s.audit(ctx, by.Username, EventPictureRemoved, target.Username, "")
	}
	return nil
}

// Picture returns an account's image and its content type.
func (s *Service) Picture(ctx context.Context, by, target User) ([]byte, string, error) {
	if by.ID != target.ID && !by.Can(PermUsersManage) {
		return nil, "", ErrForbidden
	}
	return s.store.picture(ctx, target.ID)
}

func checkPicture(data []byte) (string, error) {
	if len(data) == 0 {
		return "", inputErr("picture_not_image", "the picture is empty")
	}
	if len(data) > MaxPictureBytes {
		return "", inputErr("picture_too_large", "the picture is too large", "max_kb", MaxPictureBytes>>10)
	}
	var kind string
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		kind = "image/png"
	case bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}):
		kind = "image/jpeg"
	default:
		return "", inputErr("picture_not_image", "the picture must be a PNG or a JPEG")
	}
	// The size is read from the header first: a small file can claim a huge
	// image, and decoding it would allocate that much.
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return "", inputErr("picture_not_image", "the picture must be a PNG or a JPEG")
	}
	if cfg.Width > MaxPictureSide || cfg.Height > MaxPictureSide || cfg.Width < minPictureSide || cfg.Height < minPictureSide {
		return "", inputErr("picture_dimensions", "the picture must be between 16 and 1024 pixels on each side", "max", MaxPictureSide)
	}
	// Then the whole file is decoded, so a file that only starts like an image is refused.
	if kind == "image/png" {
		_, err = png.Decode(bytes.NewReader(data))
	} else {
		_, err = jpeg.Decode(bytes.NewReader(data))
	}
	if err != nil {
		return "", inputErr("picture_not_image", "the picture must be a PNG or a JPEG")
	}
	return kind, nil
}

// decodePictureBody takes the base64 of the picture from the JSON of a request.
func decodePictureBody(s string) ([]byte, error) {
	data, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, inputErr("picture_not_image", "the picture is not valid base64")
	}
	return data, nil
}
