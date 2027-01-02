// Package ical writes a calendar file other calendars open (RFC 5545).
package ical

import (
	"bytes"
	"strings"
	"time"
)

// Event is one entry: at an instant, or on a whole day.
type Event struct {
	ID, Title, Location string
	Starts, Ends        *time.Time
	Day                 string // YYYY-MM-DD, when Starts is nil
}

// File is the events as a calendar file. product names who wrote it.
func File(product string, list []Event, now time.Time) []byte {
	var b bytes.Buffer
	esc := strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r", "", "\n", `\n`)
	put := func(name, v string) { // lines fold at 75 bytes, never inside a character
		l, n := name+":"+v, 0
		for _, r := range l {
			if c := len(string(r)); n+c > 74 {
				b.WriteString("\r\n ")
				n = 1 + c
			} else {
				n += c
			}
			b.WriteRune(r)
		}
		b.WriteString("\r\n")
	}
	const stamp = "20060102T150405Z"
	put("BEGIN", "VCALENDAR")
	put("VERSION", "2.0")
	put("PRODID", "-//OPEN x CMS//"+product+"//EN")
	for _, e := range list {
		put("BEGIN", "VEVENT")
		put("UID", e.ID+"@openxcms")
		put("DTSTAMP", now.UTC().Format(stamp))
		if e.Starts != nil {
			put("DTSTART", e.Starts.UTC().Format(stamp))
			if e.Ends != nil {
				put("DTEND", e.Ends.UTC().Format(stamp))
			}
		} else {
			put("DTSTART;VALUE=DATE", strings.ReplaceAll(e.Day, "-", ""))
		}
		put("SUMMARY", esc.Replace(e.Title))
		if e.Location != "" {
			put("LOCATION", esc.Replace(e.Location))
		}
		put("END", "VEVENT")
	}
	put("END", "VCALENDAR")
	return b.Bytes()
}
