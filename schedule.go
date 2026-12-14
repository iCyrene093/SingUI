package main

import (
	"errors"
	"fmt"
	"strings"
	"time"
	_ "time/tzdata"
)

// A schedule uses wall-clock time. Keeping the zone name preserves daylight
// saving changes even on hosts with no system zoneinfo database.
type Schedule struct {
	Cycle, Zone, At     string
	Weekday, Day, Month int
}

func (s Schedule) enabled() bool { return s.Cycle != "" && s.Cycle != "off" }
func (s Schedule) validate() error {
	if !s.enabled() {
		return nil
	}
	switch s.Cycle {
	case "daily", "weekly", "monthly", "yearly":
	default:
		return errors.New("重置周期无效")
	}
	if s.Zone == "" || s.Zone == "Local" || len(s.Zone) > 100 {
		return errors.New("请选择时区")
	}
	if _, err := time.LoadLocation(s.Zone); err != nil {
		return errors.New("时区无效")
	}
	if _, err := time.Parse("15:04", s.At); err != nil || len(s.At) != 5 || s.Weekday < 1 || s.Weekday > 7 || s.Day < 1 || s.Day > 31 || s.Month < 1 || s.Month > 12 {
		return errors.New("重置日期或时间无效")
	}
	return nil
}

// Do calendar arithmetic on a neutral civil date. A skipped hour runs at
// the first observed minute after the gap. A repeated hour cannot run twice.
func (s Schedule) boundary(now time.Time) string {
	loc, err := time.LoadLocation(s.Zone)
	if err != nil {
		return ""
	}
	local := now.In(loc)
	y, m, d := local.Date()
	date := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	if local.Format("15:04") < s.At {
		date = date.AddDate(0, 0, -1)
	}
	switch s.Cycle {
	case "weekly":
		date = date.AddDate(0, 0, -((int(date.Weekday()) + 7 - s.Weekday) % 7))
	case "monthly", "yearly":
		y, m, _ = date.Date()
		if s.Cycle == "yearly" {
			m = time.Month(s.Month)
		}
		target := func() time.Time {
			last := time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC)
			return last.AddDate(0, 0, min(s.Day-last.Day(), 0))
		}
		if target().After(date) {
			if s.Cycle == "monthly" {
				m--
			} else {
				y--
			}
		}
		date = target()
	}
	return fmt.Sprintf("%s|%s|%s|%d|%d|%d|%s", s.Cycle, s.Zone, s.At, s.Weekday, s.Day, s.Month, date.Format("20060102"))
}
func (c Config) periods(now time.Time, old map[string]string) (map[string]string, []string) {
	next := map[string]string{}
	var due []string
	cache := map[Schedule]string{}
	add := func(id string, s Schedule) {
		if !s.enabled() {
			return
		}
		k, ok := cache[s]
		if !ok {
			k = s.boundary(now)
			cache[s] = k
		}
		prev := old[id]
		if len(k) > 8 && len(prev) == len(k) && strings.HasPrefix(prev, k[:len(k)-8]) {
			if prev < k {
				due = append(due, id)
			} else {
				k = prev
			}
		}
		next[id] = k
	}
	for _, u := range c.Users {
		s := u.Reset
		if s.Cycle == "" {
			s = c.Reset
		}
		add(u.ID, s)
	}
	for _, i := range c.Inbounds {
		add(i.ID, c.Reset)
	}
	for _, tag := range c.outTags() {
		add("out:"+tag, c.Reset)
	}
	return next, due
}
