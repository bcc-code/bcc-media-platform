// Package uistrings formats short translated UI texts (counts, durations, date ranges) returned by the API.
package uistrings

import (
	"embed"
	"encoding/json"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/bcc-code/bcc-media-platform/backend/utils"
	"github.com/goodsign/monday"
	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"
)

//go:embed locales/*.json
var localeFiles embed.FS

const fallbackLanguage = "en"

// Noun is a countable catalogue entry.
type Noun string

const (
	Seasons  Noun = "seasons"
	Episodes Noun = "episodes"
	Items    Noun = "items"
)

type dateLayouts struct {
	SameDay   string    `json:"same_day"`
	SameMonth [3]string `json:"same_month"`
	SameYear  [3]string `json:"same_year"`
	Other     [3]string `json:"other"`
}

type catalog struct {
	Seasons      map[string]string `json:"seasons"`
	Episodes     map[string]string `json:"episodes"`
	Items        map[string]string `json:"items"`
	HoursMinutes string            `json:"hours_minutes"`
	Hours        string            `json:"hours"`
	Minutes      string            `json:"minutes"`
	Dates        dateLayouts       `json:"dates"`
}

var catalogs = mustLoad()

func mustLoad() map[string]*catalog {
	entries, err := localeFiles.ReadDir("locales")
	if err != nil {
		panic(err)
	}
	res := map[string]*catalog{}
	for _, e := range entries {
		data, err := localeFiles.ReadFile(path.Join("locales", e.Name()))
		if err != nil {
			panic(err)
		}
		c := &catalog{}
		if err := json.Unmarshal(data, c); err != nil {
			panic(e.Name() + ": " + err.Error())
		}
		res[strings.TrimSuffix(e.Name(), ".json")] = c
	}
	return res
}

// Localizer formats texts in one language.
type Localizer struct {
	lang   string
	tag    language.Tag
	c      *catalog
	locale monday.Locale
}

// For picks the first of the preferred languages that has a catalogue, English if none does.
func For(languages []string) Localizer {
	lang := fallbackLanguage
	for _, l := range languages {
		if l == "nb" || l == "nn" {
			l = "no"
		}
		if _, ok := catalogs[l]; ok {
			lang = l
			break
		}
	}
	return Localizer{
		lang:   lang,
		tag:    language.Make(lang),
		c:      catalogs[lang],
		locale: utils.MondayLocale([]string{lang}),
	}
}

var pluralKeys = map[plural.Form]string{
	plural.Zero:  "zero",
	plural.One:   "one",
	plural.Two:   "two",
	plural.Few:   "few",
	plural.Many:  "many",
	plural.Other: "other",
}

// Count returns e.g. "3 seasons".
func (l Localizer) Count(noun Noun, n int) string {
	var forms map[string]string
	switch noun {
	case Seasons:
		forms = l.c.Seasons
	case Episodes:
		forms = l.c.Episodes
	case Items:
		forms = l.c.Items
	}
	form, ok := forms[pluralKeys[plural.Cardinal.MatchPlural(l.tag, n%10_000_000, 0, 0, 0, 0)]]
	if !ok {
		form = forms["other"]
	}
	return strings.ReplaceAll(form, "{n}", strconv.Itoa(n))
}

// Duration returns e.g. "2 h 15 min", rounded to minutes; empty for zero.
func (l Localizer) Duration(seconds int) string {
	minutes := (seconds + 30) / 60
	if minutes == 0 && seconds > 0 {
		minutes = 1
	}
	h, m := minutes/60, minutes%60
	r := strings.NewReplacer("{h}", strconv.Itoa(h), "{m}", strconv.Itoa(m))
	switch {
	case minutes == 0:
		return ""
	case h == 0:
		return r.Replace(l.c.Minutes)
	case m == 0:
		return r.Replace(l.c.Hours)
	}
	return r.Replace(l.c.HoursMinutes)
}

// DateRange returns e.g. "1–3 August", using the dates as given (convert the time zone first).
func (l Localizer) DateRange(start, end time.Time) string {
	d := l.c.Dates
	sy, sm, sd := start.Date()
	ey, em, ed := end.Date()
	var layouts [3]string
	switch {
	case !end.After(start) || (sy == ey && sm == em && sd == ed):
		return monday.Format(start, d.SameDay, l.locale)
	case sy == ey && sm == em:
		layouts = d.SameMonth
	case sy == ey:
		layouts = d.SameYear
	default:
		layouts = d.Other
	}
	return monday.Format(start, layouts[0], l.locale) + layouts[1] + monday.Format(end, layouts[2], l.locale)
}

// Join joins the non-empty parts with a centre dot.
func Join(parts ...string) string {
	var res []string
	for _, p := range parts {
		if p != "" {
			res = append(res, p)
		}
	}
	return strings.Join(res, " · ")
}
