package uistrings

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestCatalogsComplete(t *testing.T) {
	for lang, c := range catalogs {
		for _, forms := range []map[string]string{c.Seasons, c.Episodes, c.Items} {
			assert.NotEmpty(t, forms["other"], lang)
		}
		assert.NotEmpty(t, c.HoursMinutes, lang)
		assert.NotEmpty(t, c.Hours, lang)
		assert.NotEmpty(t, c.Minutes, lang)
		assert.NotEmpty(t, c.Dates.SameDay, lang)
		assert.NotEmpty(t, c.Dates.SameMonth[2], lang)
		assert.NotEmpty(t, c.Dates.SameYear[2], lang)
		assert.NotEmpty(t, c.Dates.Other[2], lang)
	}
}

func TestFor(t *testing.T) {
	assert.Equal(t, "no", For([]string{"nb", "en"}).lang)
	assert.Equal(t, "de", For([]string{"xx", "de"}).lang)
	assert.Equal(t, "en", For([]string{"kha"}).lang)
	assert.Equal(t, "en", For(nil).lang)
}

func TestCount(t *testing.T) {
	en := For([]string{"en"})
	assert.Equal(t, "1 season", en.Count(Seasons, 1))
	assert.Equal(t, "3 seasons", en.Count(Seasons, 3))
	ru := For([]string{"ru"})
	assert.Equal(t, "1 эпизод", ru.Count(Episodes, 1))
	assert.Equal(t, "3 эпизода", ru.Count(Episodes, 3))
	assert.Equal(t, "5 эпизодов", ru.Count(Episodes, 5))
	assert.Equal(t, "21 эпизод", ru.Count(Episodes, 21))
	sl := For([]string{"sl"})
	assert.Equal(t, "2 sezoni", sl.Count(Seasons, 2))
	assert.Equal(t, "5 sezon", sl.Count(Seasons, 5))
	assert.Equal(t, "4 集", For([]string{"zh"}).Count(Episodes, 4))
}

func TestDuration(t *testing.T) {
	en := For([]string{"en"})
	assert.Equal(t, "", en.Duration(0))
	assert.Equal(t, "1 min", en.Duration(10))
	assert.Equal(t, "45 min", en.Duration(45*60))
	assert.Equal(t, "2 h", en.Duration(2*3600+10))
	assert.Equal(t, "2 h 15 min", en.Duration(2*3600+15*60))
	assert.Equal(t, "2 Std. 15 Min.", For([]string{"de"}).Duration(2*3600+15*60))
}

func TestDateRange(t *testing.T) {
	d := func(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 10, 0, 0, 0, time.UTC) }
	en := For([]string{"en"})
	assert.Equal(t, "1–3 August", en.DateRange(d(2026, 8, 1), d(2026, 8, 3)))
	assert.Equal(t, "1 August", en.DateRange(d(2026, 8, 1), d(2026, 8, 1)))
	assert.Equal(t, "30 July – 2 August", en.DateRange(d(2026, 7, 30), d(2026, 8, 2)))
	assert.Equal(t, "30 December 2025 – 2 January 2026", en.DateRange(d(2025, 12, 30), d(2026, 1, 2)))
	assert.Equal(t, "1.–3. august", For([]string{"no"}).DateRange(d(2026, 8, 1), d(2026, 8, 3)))
	assert.Equal(t, "1.–3. August", For([]string{"de"}).DateRange(d(2026, 8, 1), d(2026, 8, 3)))
	assert.Equal(t, "8月1日–3日", For([]string{"zh"}).DateRange(d(2026, 8, 1), d(2026, 8, 3)))
}

func TestJoin(t *testing.T) {
	assert.Equal(t, "a · b", Join("a", "", "b"))
	assert.Equal(t, "", Join("", ""))
}
