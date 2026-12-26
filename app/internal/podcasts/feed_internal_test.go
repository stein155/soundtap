// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package podcasts

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"
)

const feedHead = `<?xml version="1.0" encoding="UTF-8"?>
<rss xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd" version="2.0"><channel>
<title>Broncode</title><itunes:image href="https://img.example.org/show.jpg"/>
<image><url>https://img.example.org/old.jpg</url><title>Not the show</title></image>`

// day is the nth day an episode came out.
func day(n int) time.Time { return time.Date(2021, 1, 1, 6, 0, 0, 0, time.UTC).AddDate(0, 0, n) }

// item is the episode of a day.
func item(number int) string {
	return fmt.Sprintf(`<item><title>Episode %d</title><guid>id-%d</guid><pubDate>%s</pubDate>
<description><![CDATA[<p>%s</p>]]></description><itunes:duration>22:05</itunes:duration>
<enclosure url="https://media.example.org/%d.mp3" type="audio/mpeg" length="1"/></item>`,
		number, number, day(number).Format(time.RFC1123Z), strings.Repeat("notes ", 50), number)
}

// counter says how much of a feed was read.
type counter struct {
	src  io.Reader
	read int
}

func (c *counter) Read(p []byte) (int, error) {
	n, err := c.src.Read(p)
	c.read += n

	return n, err //nolint:wrapcheck // a pass-through
}

func parse(t *testing.T, feed string) Feed {
	t.Helper()

	got, err := parseFeed(strings.NewReader(feed))
	if err != nil {
		t.Fatal(err)
	}

	return got
}

func TestParseFeedReadsTheNewestOfALongFeed(t *testing.T) {
	t.Parallel()

	var feed strings.Builder

	feed.WriteString(feedHead)

	for n := 2000; n > 0; n-- {
		feed.WriteString(item(n))
	}

	src := &counter{src: strings.NewReader(feed.String()), read: 0}

	got, err := parseFeed(src)
	if err != nil {
		t.Fatal(err)
	}

	if got.Name != "Broncode" || got.Art != "https://img.example.org/show.jpg" || len(got.Episodes) != maxEpisodes {
		t.Fatalf("show %q %q with %d episodes", got.Name, got.Art, len(got.Episodes))
	}

	want := Episode{
		ID: "id-2000", Title: "Episode 2000", URL: "https://media.example.org/2000.mp3", Art: "",
		Published:  day(2000).UnixMilli(),
		DurationMs: (22*time.Minute + 5*time.Second).Milliseconds(),
	}
	if got.Episodes[0] != want {
		t.Errorf("newest %+v, want %+v", got.Episodes[0], want)
	}

	if src.read > feed.Len()/10 {
		t.Errorf("read %d of %d bytes for %d episodes", src.read, feed.Len(), maxEpisodes)
	}
}

func TestParseFeedOldestFirst(t *testing.T) {
	t.Parallel()

	var feed strings.Builder

	feed.WriteString(feedHead)

	for n := 1; n <= 100; n++ {
		feed.WriteString(item(n))
	}

	feed.WriteString("</channel></rss>")

	got := parse(t, feed.String())
	if len(got.Episodes) != maxEpisodes || got.Episodes[0].ID != "id-100" || got.Episodes[29].ID != "id-71" {
		t.Errorf("%d episodes, first %s", len(got.Episodes), got.Episodes[0].ID)
	}
}

func TestParseFeedKeepsWhatCameBeforeACut(t *testing.T) {
	t.Parallel()

	whole := feedHead + item(3) + item(2)
	for _, feed := range []string{whole + item(1)[:200], whole + "<item><title>a & b <</title>"} {
		if got := parse(t, feed); len(got.Episodes) != 2 {
			t.Errorf("%d episodes", len(got.Episodes))
		}
	}
}

// A feed shaped as no feed is, elements nested millions deep or one tag of millions of
// attributes, is not read on: the decoder holds all of them at once, many times their size,
// and 9 MiB of them took more memory than a speaker has.
func TestParseFeedStopsAtWhatNoFeedHas(t *testing.T) {
	t.Parallel()

	deep := strings.Repeat("<a>", longFeedBytes/len("<a>"))
	attributes := "<item" + strings.Repeat(" c", longFeedBytes/2) + ">"

	var namespaces strings.Builder
	for n := range 2000 {
		fmt.Fprintf(&namespaces, ` xmlns:p%d=""`, n)
	}

	whole := feedHead + item(2) + item(1)

	for name, feed := range map[string]string{
		"nested before the show": strings.Replace(feedHead, "<channel>", deep, 1),
		"nested in the show":     whole + deep,
		"nested in an episode":   whole + "<item><title>" + deep,
		"attributes":             whole + "<item" + strings.Repeat(" a", longFeedBytes/2) + ">",
		"quoted attributes":      whole + "<item" + strings.Repeat(` a=">"`, longFeedBytes/6) + ">",
		"a long name":            whole + "<" + strings.Repeat("a", longFeedBytes) + ">",
		// The decoder nests < and > inside a directive, and CDATA means nothing there.
		"a tag after a directive": whole + "<!DOCTYPE x <y> <![CDATA[ > >" + attributes,
		// <!--> opens a comment that the > does not close.
		"a tag after <!-->": whole + "<!--> <x ' --> <item b='>'" + attributes[len("<item"):],
		// The decoder keeps a tag's namespaces until the element closes.
		"namespaces": whole + strings.Repeat("<a"+namespaces.String()+">", 1000),
	} {
		src := &counter{src: strings.NewReader(feed), read: 0}
		got, _ := parseFeed(src)

		if want := map[bool]int{true: 0, false: 2}[name == "nested before the show"]; len(got.Episodes) != want {
			t.Errorf("%s: %d episodes, want %d", name, len(got.Episodes), want)
		}

		if src.read > 1<<20 {
			t.Errorf("%s: read %d bytes", name, src.read)
		}
	}
}

// Notes, comments and a long signed address are what feeds do have.
func TestParseFeedReadsLongNotesAndComments(t *testing.T) {
	t.Parallel()

	notes := strings.Repeat(`<p class="x">"Quoted" & <b>bold</b> > less</p>`, 20000)
	signed := "https://media.example.org/1.mp3?sig=" + strings.Repeat("a", maxURL-100)
	long := "<item><title>Long</title><guid>long</guid><description><![CDATA[" + notes + "]]></description>" +
		`<enclosure url="` + signed + `" type="audio/mpeg"/></item>`
	// HTML outside CDATA leaves line breaks and pictures open.
	raw := "<item><title>Raw</title><guid>raw</guid><description>" + strings.Repeat("a<br>b<img src=x><hr>", 100) +
		`</description><enclosure url="https://media.example.org/raw.mp3" type="audio/mpeg"/></item>`
	feed := feedHead + "<!-- \"<'>\" --><!DOCTYPE rss [<!ENTITY x '>'> <!-- > -->]>" + item(4) + long +
		"<?pi \"x>\" ?>" + raw + item(1) + "</channel></rss>"

	got := parse(t, feed)
	if len(got.Episodes) != 4 || got.Episodes[1].ID != "long" || got.Episodes[1].URL != signed ||
		got.Episodes[2].ID != "raw" {
		t.Fatalf("episodes %+v", got.Episodes)
	}
}

func TestParseFeedLeavesOutWhatCannotPlay(t *testing.T) {
	t.Parallel()

	const enclosure = `<item><title>x</title><enclosure url="%s" type="%s"/></item>`

	var feed strings.Builder

	feed.WriteString(feedHead)

	for _, bad := range [][2]string{
		{"https://media.example.org/v.mp4", "video/mp4"},
		{"file:///etc/passwd", "audio/mpeg"},
		{"http://127.0.0.1/api/factory-reset", "audio/mpeg"},
		{"http://192.168.1.1/x.mp3", "audio/mpeg"},
		{"http://169.254.169.254/x.mp3", "audio/mpeg"},
		{"http://[::1]/x.mp3", "audio/mpeg"},
	} {
		fmt.Fprintf(&feed, enclosure, bad[0], bad[1])
	}

	feed.WriteString("<item><title>only words</title></item>")
	fmt.Fprintf(&feed, enclosure, "https://media.example.org/a.mp3", "")

	got := parse(t, feed.String())
	if len(got.Episodes) != 1 || got.Episodes[0].ID != "https://media.example.org/a.mp3" {
		t.Errorf("episodes %+v", got.Episodes)
	}
}

// TestParseFeedGivesEachEpisodeItsOwnID: feeds that give several episodes one guid exist. The
// page plays and remembers an episode by its id, so a second one under the same id played the
// first and shared its place. They go by their address instead, and keep it when a new one comes
// out; the same episode twice is listed once.
func TestParseFeedGivesEachEpisodeItsOwnID(t *testing.T) {
	t.Parallel()

	const episode = `<item><title>%s</title><guid>https://show.example.org/</guid>` +
		`<enclosure url="https://media.example.org/%s.mp3" type="audio/mpeg"/></item>`

	ids := func(items ...string) []string {
		got := parse(t, feedHead+strings.Join(items, "")+"</channel></rss>")

		ids := make([]string, 0, len(got.Episodes))
		for _, e := range got.Episodes {
			ids = append(ids, e.Title+" "+e.ID)
		}

		return ids
	}

	first := fmt.Sprintf(episode, "A", "a")
	second, third := fmt.Sprintf(episode, "B", "b"), fmt.Sprintf(episode, "C", "c")

	for _, feed := range []struct {
		items []string
		want  []string
	}{
		{
			[]string{first, third, first},
			[]string{"A https://media.example.org/a.mp3", "C https://media.example.org/c.mp3"},
		},
		{
			[]string{second, first, third},
			[]string{
				"B https://media.example.org/b.mp3", "A https://media.example.org/a.mp3",
				"C https://media.example.org/c.mp3",
			},
		},
	} {
		if got := ids(feed.items...); !slices.Equal(got, feed.want) {
			t.Errorf("episodes %q, want %q", got, feed.want)
		}
	}
}

func TestParseFeedLatin1(t *testing.T) {
	t.Parallel()

	feed := strings.Replace(feedHead, "UTF-8", "ISO-8859-1", 1)
	feed = strings.Replace(feed, "Broncode", "Caf\xe9 &eacute;&amp;", 1) + item(1)

	if got := parse(t, feed); got.Name != "Café é&" {
		t.Errorf("name %q", got.Name)
	}
}

// A second encoding declaration put a second reader on the first, and every one after it
// another: the bytes above ASCII grew with each, a kilobyte of feed into gigabytes.
func TestParseFeedTakesOneEncoding(t *testing.T) {
	t.Parallel()

	declaration := `<?xml version="1.0" encoding="ISO-8859-1"?>`
	feed := strings.Replace(feedHead, "UTF-8", "ISO-8859-1", 1) + item(1) + declaration + declaration +
		strings.Replace(item(2), "Episode 2", "Caf\xe9", 1)

	got, err := parseFeed(strings.NewReader(feed))
	if err != nil || len(got.Episodes) != 1 || got.Episodes[0].Title != "Episode 1" {
		t.Fatalf("episodes %+v, %v", got.Episodes, err)
	}
}

// A feed from Windows keeps its curly quotes, its dash and its euro sign, also when it calls
// itself ISO-8859-1.
func TestParseFeedWindows1252(t *testing.T) {
	t.Parallel()

	for _, label := range []string{"windows-1252", "ISO-8859-1"} {
		feed := strings.Replace(feedHead, "UTF-8", label, 1)
		feed = strings.Replace(feed, "Broncode", "\x93Caf\xe9\x94 \x96 \x805", 1) + item(1)

		if got := parse(t, feed); got.Name != "“Café” – €5" {
			t.Errorf("%s: name %q", label, got.Name)
		}
	}
}

func TestParseFeedRefusesAPage(t *testing.T) {
	t.Parallel()

	for _, page := range []string{
		"", "<html><head><title>Not found</title></head></html>", feedHead + "</channel></rss>",
	} {
		_, err := parseFeed(strings.NewReader(page))
		if err == nil {
			t.Errorf("%.40q read as a podcast", page)
		}
	}
}

func TestDurationAndDate(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]time.Duration{
		"1325": 1325 * time.Second, "22:05": 1325 * time.Second, "1:02:03": 3723 * time.Second,
		"90.5": 90 * time.Second, "": 0, "soon": 0, "-3": 0, "1:2:3:4": 0,
		// As 32-bit code, which the speaker runs, this came out negative.
		"1000000:00:00": 1e6 * time.Hour,
	} {
		if got := duration(text); got != want {
			t.Errorf("duration %q = %v, want %v", text, got, want)
		}
	}

	for text, known := range map[string]bool{
		"Thu, 24 Dec 2026 06:00:00 +0100": true, "Thu, 24 Dec 2026 06:00:00 GMT": true,
		"2026-12-24T06:00:00Z": true, "yesterday": false,
	} {
		if got := published(text) != 0; got != known {
			t.Errorf("date %q read: %v", text, got)
		}
	}
}

// RFC 822 also names the zones of North America, and a feed may leave the zone out. Read where
// no zone of that name is known, as on the speaker, a name went for UTC: an episode out at
// 20:00 on New Year's Eve in Los Angeles came out on the 31st, not on New Year's Day. A date
// without a zone was no date at all.
func TestDatesWithAZoneNameOrNone(t *testing.T) {
	t.Parallel()

	newYear := time.Date(2027, 1, 1, 4, 0, 0, 0, time.UTC)

	for text, want := range map[string]time.Time{
		"Thu, 31 Dec 2026 20:00:00 PST": newYear, "Thu, 31 Dec 2026 21:00:00 PDT": newYear,
		"Thu, 31 Dec 2026 21:00:00 MST": newYear, "Thu, 31 Dec 2026 22:00:00 MDT": newYear,
		"Thu, 31 Dec 2026 22:00:00 CST": newYear, "Thu, 31 Dec 2026 23:00:00 CDT": newYear,
		"Thu, 31 Dec 2026 23:00:00 EST": newYear, "Fri, 1 Jan 2027 00:00:00 EDT": newYear,
		"Thu, 31 Dec 26 23:00 est": newYear, "Fri, 01 Jan 2027 04:00:00 Z": newYear,
		"Fri, 01 Jan 2027 04:00:00": newYear, "Fri, 01 Jan 2027 04:00": newYear,
		"2027-01-01T04:00:00": newYear,
		// What was read before stays as it was.
		"Fri, 01 Jan 2027 05:00:00 +0100": newYear, "Fri, 01 Jan 2027 04:00:00 GMT": newYear,
		"Fri, 01 Jan 2027 04:00:00 UT": newYear, "Thu, 31 Dec 26 23:00:00 -0500": newYear,
		"2027-01-01T05:00:00+01:00": newYear, "2027-01-01T04:00:00.000Z": newYear,
	} {
		if got := published(text); got != want.UnixMilli() {
			t.Errorf("date %q read as %v, want %v", text, time.UnixMilli(got).UTC(), want)
		}
	}
}

// One episode without a date leaves a feed in its own order; one dated without a zone is
// dated.
func TestAFeedDatedWithoutZonesComesNewestFirst(t *testing.T) {
	t.Parallel()

	var feed strings.Builder

	feed.WriteString(feedHead)

	for n := range 3 {
		fmt.Fprintf(&feed, `<item><title>Episode %d</title><guid>id-%d</guid><pubDate>%s</pubDate>
<enclosure url="https://media.example.org/%d.mp3" type="audio/mpeg"/></item>`,
			n, n, day(n).Format("Mon, 02 Jan 2006 15:04:05"), n)
	}

	feed.WriteString(`</channel></rss>`)

	got := parse(t, feed.String())
	if len(got.Episodes) != 3 || got.Episodes[0].ID != "id-2" || got.Episodes[2].ID != "id-0" {
		t.Fatalf("episodes = %+v, want id-2 first and id-0 last", got.Episodes)
	}
}
