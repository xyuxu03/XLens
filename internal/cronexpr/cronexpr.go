// Package cronexpr implements a minimal standard 5-field cron expression
// parser and next-fire computation (minute hour day-of-month month
// day-of-week). It supports *, lists (a,b), ranges (a-b), steps (*/n, a-b/n)
// and the @hourly/@daily/@weekly/@monthly shorthands. No external dependency.
package cronexpr

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Schedule is a parsed cron expression.
type Schedule struct {
	expr          string
	minute        field
	hour          field
	dom           field
	month         field
	dow           field
	domRestricted bool
	dowRestricted bool
}

// field is a bitset of allowed values.
type field struct {
	bits uint64
	any  bool
}

func (f field) has(v int) bool { return f.any || f.bits&(1<<uint(v)) != 0 }

// Parse parses a 5-field cron expression.
func Parse(expr string) (*Schedule, error) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return nil, fmt.Errorf("empty cron expression")
	}
	if strings.HasPrefix(expr, "@") {
		switch expr {
		case "@hourly":
			expr = "0 * * * *"
		case "@daily", "@midnight":
			expr = "0 0 * * *"
		case "@weekly":
			expr = "0 0 * * 0"
		case "@monthly":
			expr = "0 0 1 * *"
		case "@yearly", "@annually":
			expr = "0 0 1 1 *"
		default:
			return nil, fmt.Errorf("unknown shorthand %q", expr)
		}
	}
	parts := strings.Fields(expr)
	if len(parts) != 5 {
		return nil, fmt.Errorf("cron expression must have 5 fields, got %d", len(parts))
	}
	min, err := parseField(parts[0], 0, 59)
	if err != nil {
		return nil, fmt.Errorf("minute: %w", err)
	}
	hr, err := parseField(parts[1], 0, 23)
	if err != nil {
		return nil, fmt.Errorf("hour: %w", err)
	}
	dom, err := parseField(parts[2], 1, 31)
	if err != nil {
		return nil, fmt.Errorf("day-of-month: %w", err)
	}
	mon, err := parseField(parts[3], 1, 12)
	if err != nil {
		return nil, fmt.Errorf("month: %w", err)
	}
	dow, err := parseField(parts[4], 0, 7)
	if err != nil {
		return nil, fmt.Errorf("day-of-week: %w", err)
	}
	// Normalize Sunday (7 → 0).
	if dow.bits&(1<<7) != 0 {
		dow.bits |= 1 << 0
		dow.bits &^= 1 << 7
	}
	return &Schedule{
		expr:          expr,
		minute:        min,
		hour:          hr,
		dom:           dom,
		month:         mon,
		dow:           dow,
		domRestricted: parts[2] != "*",
		dowRestricted: parts[4] != "*",
	}, nil
}

// Expression returns the normalized expression.
func (s *Schedule) Expression() string { return s.expr }

func parseField(raw string, min, max int) (field, error) {
	if raw == "*" {
		return field{any: true}, nil
	}
	var f field
	for _, part := range strings.Split(raw, ",") {
		if part == "" {
			return field{}, fmt.Errorf("empty list element")
		}
		step := 1
		if i := strings.IndexByte(part, '/'); i >= 0 {
			s, err := strconv.Atoi(part[i+1:])
			if err != nil || s <= 0 {
				return field{}, fmt.Errorf("invalid step %q", part)
			}
			step = s
			part = part[:i]
		}
		lo, hi := min, max
		switch {
		case part == "*":
			// full range
		case strings.Contains(part, "-"):
			bounds := strings.SplitN(part, "-", 2)
			a, err1 := strconv.Atoi(bounds[0])
			b, err2 := strconv.Atoi(bounds[1])
			if err1 != nil || err2 != nil {
				return field{}, fmt.Errorf("invalid range %q", part)
			}
			lo, hi = a, b
		default:
			v, err := strconv.Atoi(part)
			if err != nil {
				return field{}, fmt.Errorf("invalid value %q", part)
			}
			lo, hi = v, v
		}
		if lo < min || hi > max || lo > hi {
			return field{}, fmt.Errorf("value out of range [%d,%d]: %q", min, max, part)
		}
		for v := lo; v <= hi; v += step {
			f.bits |= 1 << uint(v)
		}
	}
	return f, nil
}

// Next returns the first fire time strictly after `from`, or the zero time if
// none is found within 5 years. The result keeps from's location.
func (s *Schedule) Next(from time.Time) time.Time {
	loc := from.Location()
	t := time.Date(from.Year(), from.Month(), from.Day(), from.Hour(), from.Minute(), 0, 0, loc).Add(time.Minute)
	limit := from.AddDate(5, 0, 0)
	for t.Before(limit) {
		if !s.month.has(int(t.Month())) {
			t = time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, loc).AddDate(0, 1, 0)
			continue
		}
		if !s.dayMatches(t) {
			t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1)
			continue
		}
		if !s.hour.has(t.Hour()) {
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, loc).Add(time.Hour)
			continue
		}
		if !s.minute.has(t.Minute()) {
			t = t.Add(time.Minute)
			continue
		}
		return t
	}
	return time.Time{}
}

// dayMatches applies Vixie cron day semantics: when both DOM and DOW are
// restricted, a day matches if either does; otherwise the restricted field(s)
// must match.
func (s *Schedule) dayMatches(t time.Time) bool {
	domOK := s.dom.has(t.Day())
	dowOK := s.dow.has(int(t.Weekday()))
	switch {
	case s.domRestricted && s.dowRestricted:
		return domOK || dowOK
	case s.domRestricted:
		return domOK
	case s.dowRestricted:
		return dowOK
	default:
		return true
	}
}
