package automation

import (
	"strconv"
	"strings"
	"time"
)

// MatchCron reports whether t (evaluated in its own location, typically the
// hub's local time) matches the 5-field cron expression expr. Invalid
// expressions return false.
func MatchCron(expr string, t time.Time) bool {
	if !validCron5(expr) {
		return false
	}
	fields := strings.Fields(expr)
	vals := [5]int{
		t.Minute(),
		t.Hour(),
		t.Day(),
		int(t.Month()),
		int(t.Weekday()), // Sunday = 0
	}
	for i, f := range fields {
		lo, hi := cronFields[i].min, cronFields[i].max
		val := vals[i]
		matched := false
		for _, item := range strings.Split(f, ",") {
			if matchCronItem(item, lo, hi, val, i == 4) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func matchCronItem(item string, lo, hi, val int, isWeekday bool) bool {
	base, stepStr, stepped := strings.Cut(item, "/")
	step := 1
	if stepped {
		var err error
		step, err = strconv.Atoi(stepStr)
		if err != nil || step <= 0 {
			return false
		}
	}
	start, end := lo, hi
	if base != "*" {
		fromStr, toStr, ranged := strings.Cut(base, "-")
		a, ok := cronNumber(fromStr, lo, hi)
		if !ok {
			return false
		}
		start, end = a, a
		if ranged {
			b, ok := cronNumber(toStr, a, hi)
			if !ok {
				return false
			}
			end = b
		}
	}
	check := func(v int) bool {
		return v >= start && v <= end && (v-start)%step == 0
	}
	if check(val) {
		return true
	}
	// Weekday 7 is also Sunday (0).
	if isWeekday && val == 0 && check(7) {
		return true
	}
	return false
}

// ScheduleSlot returns a deduplication slot key and true when a scheduled
// trigger should fire at now (in now's location). Non-schedule triggers return
// ("", false).
func ScheduleSlot(trig Trigger, now time.Time) (string, bool) {
	switch trig.Kind {
	case "schedule.cron":
		if MatchCron(trig.Param, now) {
			return now.Format("2006-01-02T15:04"), true
		}
		return "", false
	case "schedule.daily":
		if validHHMM(trig.Param) && now.Format("15:04") == trig.Param {
			return now.Format("2006-01-02"), true
		}
		return "", false
	default:
		return "", false
	}
}

// InsideTimeWindow reports whether t (in its own location) is within [from, to)
// in HH:MM format. Crossing midnight (from > to) is allowed.
func InsideTimeWindow(from, to string, t time.Time) bool {
	if !validHHMM(from) || !validHHMM(to) {
		return false
	}
	n := t.Hour()*60 + t.Minute()
	a := parseHHMMMinutes(from)
	b := parseHHMMMinutes(to)
	if a <= b {
		return n >= a && n < b
	}
	return n >= a || n < b
}

func parseHHMMMinutes(s string) int {
	h, _ := strconv.Atoi(s[:2])
	m, _ := strconv.Atoi(s[3:5])
	return h*60 + m
}
