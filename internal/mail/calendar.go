package mail

import (
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	maxEvents   = 20
	maxInvited  = 50
	maxCalendar = 300
)

var (
	methods   = strings.Fields("PUBLISH REQUEST REPLY ADD CANCEL REFRESH COUNTER DECLINECOUNTER")
	scheduled = strings.Fields("VEVENT VTODO VJOURNAL VFREEBUSY")
	answers   = map[string]string{"ACCEPTED": "accepted", "DECLINED": "declined", "TENTATIVE": "accepted for now", "DELEGATED": "sent somebody else"}

	// zones are the names of time zones that programs write. A name is not
	// shown to a person, so any other one is left out.
	zones = regexp.MustCompile(`^(?:UTC|GMT|(?:Africa|America|Antarctica|Arctic|Asia|Atlantic|Australia|Brazil|Canada|Etc|Europe|Indian|Pacific|US)/[A-Za-z0-9_+/-]{1,30}|[A-Z][A-Za-z. ]{1,30} Standard Time)$`)
	spans = regexp.MustCompile(`^P[0-9WDTHMS]{1,20}$`)

	unescaped = strings.NewReplacer(`\\`, `\`, `\n`, " ", `\N`, " ", `\,`, ",", `\;`, ";")
)

// property is one line of a calendar.
type property struct {
	name, value string
	params      map[string]string
}

func propertyOf(line string) (property, bool) {
	p := property{params: map[string]string{}}
	quoted, from, key := false, 0, ""
	take := func(to int) {
		piece := line[from:to]
		switch {
		case p.name == "":
			p.name = strings.ToUpper(strings.TrimSpace(piece))
		case key != "":
			if _, seen := p.params[key]; !seen {
				p.params[key] = strings.Trim(piece, `"`)
			}
		}
		from, key = to+1, ""
	}
	for i := range len(line) {
		switch c := line[i]; {
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '=' && p.name != "" && key == "":
			key, from = strings.ToUpper(line[from:i]), i+1
		case c == ';':
			take(i)
		case c == ':':
			take(i)
			p.value = line[i+1:]
			return p, p.name != ""
		}
	}
	return p, false
}

// calendar reads the lines of a calendar that have a type: its method, and
// of each event the summary, the times, the place and the people. What else
// is in it, such as a description, is a text that programs show in
// different ways or not at all, and is left out. Without an event it
// answers "".
func calendar(source string) (text string, removed int, smuggled bool) {
	var out strings.Builder
	say := func(label, value string) bool {
		w := line(value)
		removed, smuggled = removed+w.removed, smuggled || w.smuggled
		if w.text != "" {
			out.WriteString(label + ": " + clip(w.text, maxCalendar) + "\n")
		}
		return w.text != ""
	}
	var open, had []string
	method, events, invited := "", 0, 0
	for l := range unfolded(source) {
		p, ok := propertyOf(l)
		if !ok {
			continue
		}
		value := strings.ToUpper(strings.TrimSpace(p.value))
		switch {
		case p.name == "BEGIN" && len(open) < maxDepth:
			if open = append(open, value); len(open) == 2 && slices.Contains(scheduled, value) {
				events, invited, had = events+1, 0, nil
				if events == 1 && method != "" {
					say("Method", method)
				}
				if events > maxEvents {
					out.WriteString("\nThe rest of its events are left out.\n")
					return strings.TrimSpace(out.String()), removed, smuggled
				}
				out.WriteString("\n")
			}
			continue
		case p.name == "END":
			if at := slices.Index(open, value); at >= 0 {
				open = open[:at]
			}
			continue
		case p.name == "METHOD" && len(open) == 1 && method == "" && slices.Contains(methods, value):
			method = value
			continue
		case len(open) != 2 || open[0] != "VCALENDAR" || !slices.Contains(scheduled, open[1]) || slices.Contains(had, p.name):
			continue
		}
		done := false
		switch p.name {
		case "SUMMARY":
			done = say("Summary", unescaped.Replace(p.value))
		case "DTSTART":
			done = say("Start", moment(p))
		case "DTEND":
			done = say("End", moment(p))
		case "DUE":
			done = say("Due", moment(p))
		case "DURATION":
			done = spans.MatchString(value) && say("Duration", value)
		case "LOCATION":
			done = say("Location", unescaped.Replace(p.value))
		case "ORGANIZER":
			done = say("Organizer", guest(p))
		case "ATTENDEE":
			if invited++; invited <= maxInvited {
				say("Attendee", guest(p))
			} else if invited == maxInvited+1 {
				out.WriteString("The rest of its attendees are left out.\n")
			}
		}
		if done {
			had = append(had, p.name)
		}
	}
	return strings.TrimSpace(out.String()), removed, smuggled
}

// unfolded calls yield with each line of a calendar, which goes on in the
// next one when that starts with a space.
func unfolded(source string) func(yield func(string) bool) {
	return func(yield func(string) bool) {
		var whole strings.Builder
		for l := range strings.SplitSeq(source, "\n") {
			l = strings.TrimSuffix(l, "\r")
			if l != "" && (l[0] == ' ' || l[0] == '\t') {
				whole.WriteString(l[1:])
				continue
			}
			if whole.Len() > 0 && !yield(whole.String()) {
				return
			}
			whole.Reset()
			whole.WriteString(l)
		}
		if whole.Len() > 0 {
			yield(whole.String())
		}
	}
}

// moment answers a time of a calendar with its zone, or "" when it is no
// time.
func moment(p property) string {
	value := strings.TrimSpace(p.value)
	if at, err := time.Parse("20060102", value); err == nil {
		return at.Format("2006-01-02")
	}
	if at, err := time.Parse("20060102T150405Z", value); err == nil {
		return at.Format("2006-01-02 15:04") + " UTC"
	}
	at, err := time.Parse("20060102T150405", value)
	if err != nil {
		return ""
	}
	zone := p.params["TZID"]
	switch {
	case zone == "":
		zone = "no time zone given"
	case !zones.MatchString(zone):
		zone = "in a time zone that only the file names"
	}
	return at.Format("2006-01-02 15:04") + " (" + zone + ")"
}

// guest answers a person of an event by name and address, and what an
// attendee answered.
func guest(p property) string {
	address := strings.TrimSpace(p.value)
	if len(address) > 7 && strings.EqualFold(address[:7], "mailto:") {
		address = address[7:]
	} else {
		address = ""
	}
	if !strings.Contains(address, "@") || strings.ContainsAny(address, " <>") {
		address = ""
	}
	name := clip(Line(p.params["CN"]), 200)
	switch {
	case address == "":
		address = name
	case name != "" && !strings.EqualFold(name, address):
		address = name + " <" + address + ">"
	}
	if answer := answers[strings.ToUpper(p.params["PARTSTAT"])]; answer != "" && address != "" && p.name == "ATTENDEE" {
		address += ", " + answer
	}
	return address
}
