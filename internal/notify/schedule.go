package notify

import (
	"strconv"
	"strings"
	"time"
)

// ResolveLocation returns the IANA location for userTZ, falling back to hubTZ
// and then UTC (#865). "Local" is ignored unless explicitly passed as hubTZ.
func ResolveLocation(userTZ, hubTZ string) *time.Location {
	for _, candidate := range []string{strings.TrimSpace(userTZ), strings.TrimSpace(hubTZ)} {
		if candidate == "" {
			continue
		}
		if loc, err := time.LoadLocation(candidate); err == nil {
			return loc
		}
	}
	return time.UTC
}

func parseHHMM(s string) (int, int, bool) {
	if len(s) != 5 || s[2] != ':' {
		return 0, 0, false
	}
	hh, err1 := strconv.Atoi(s[:2])
	mm, err2 := strconv.Atoi(s[3:])
	if err1 != nil || err2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, 0, false
	}
	return hh, mm, true
}

// resolveWallClock returns the instant for (y, m, d, hh, mm) in loc following
// the standard IANA DST rule (#865):
//   - On a spring-forward gap (non-existent wall clock time), it advances to
//     the first valid instant after the gap.
//   - On a fall-back fold (ambiguous wall clock time), it selects the first
//     occurrence (Go's time.Date behaviour).
func resolveWallClock(y int, m time.Month, d, hh, mm int, loc *time.Location) time.Time {
	t := time.Date(y, m, d, hh, mm, 0, 0, loc)
	if t.Year() == y && t.Month() == m && t.Day() == d && t.Hour() == hh && t.Minute() == mm {
		// On a fall-back fold (ambiguous wall clock), Go's time.Date returns
		// the second occurrence; check if an earlier occurrence exists (#865).
		for _, delta := range []time.Duration{-time.Hour, -30 * time.Minute} {
			earlier := t.Add(delta)
			if earlier.Year() == y && earlier.Month() == m && earlier.Day() == d && earlier.Hour() == hh && earlier.Minute() == mm {
				return earlier
			}
		}
		return t
	}
	// Spring-forward gap: find the exact transition instant where wall clock
	// jumped past (hh, mm) by searching backwards from t (which is after the gap).
	// A DST gap is at most 2 hours; step in minutes to keep it simple and exact.
	cur := t
	for range 180 {
		prev := cur.Add(-time.Minute)
		py, pm, pd := prev.Date()
		ph, pmin, _ := prev.Clock()
		// Stop as soon as prev is before (y, m, d, hh, mm) in wall-clock order.
		if py < y || (py == y && (pm < m || (pm == m && (pd < d || (pd == d && (ph < hh || (ph == hh && pmin < mm))))))) {
			return cur
		}
		cur = prev
	}
	return t
}

// InDailyWindow reports whether now falls inside the daily [startHHMM, endHHMM)
// window in loc, using the standard IANA DST rule (#865). Windows may cross
// midnight (e.g. "22:00" to "06:00").
func InDailyWindow(now time.Time, loc *time.Location, startHHMM, endHHMM string) bool {
	if loc == nil {
		loc = time.UTC
	}
	sh, sm, ok1 := parseHHMM(startHHMM)
	eh, em, ok2 := parseHHMM(endHHMM)
	if !ok1 || !ok2 || (sh == eh && sm == em) {
		return false
	}
	localNow := now.In(loc)
	y, m, d := localNow.Date()
	crossesMidnight := sh*60+sm > eh*60+em

	for _, dayOffset := range []int{-1, 0} {
		base := time.Date(y, m, d+dayOffset, 12, 0, 0, 0, loc)
		by, bm, bd := base.Date()
		start := resolveWallClock(by, bm, bd, sh, sm, loc)
		var end time.Time
		if crossesMidnight {
			nextDay := time.Date(by, bm, bd+1, 12, 0, 0, 0, loc)
			ny, nm, nd := nextDay.Date()
			end = resolveWallClock(ny, nm, nd, eh, em, loc)
		} else {
			end = resolveWallClock(by, bm, bd, eh, em, loc)
		}
		if !localNow.Before(start) && localNow.Before(end) {
			return true
		}
	}
	return false
}

// IsQuiet reports whether now falls inside the user's quiet hours, interpreting
// them in userTZ (falling back to hubTZ, then UTC).
func IsQuiet(now time.Time, userTZ, hubTZ, quietStart, quietEnd string) bool {
	if quietStart == "" || quietEnd == "" {
		return false
	}
	return InDailyWindow(now, ResolveLocation(userTZ, hubTZ), quietStart, quietEnd)
}
