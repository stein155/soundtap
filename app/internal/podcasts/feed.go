// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package podcasts

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/stein155/soundtap/app/internal/safehttp"
)

const (
	// maxEpisodes is how many of a show's newest episodes are read and shown.
	maxEpisodes = 30
	// feedBytes ends the reading of a feed that lists its newest episode first: what comes
	// after it is older than anyone picks from here.
	feedBytes = 2 << 20
	// longFeedBytes is the cap on a feed that lists its oldest first, whose newest episodes
	// are at the end. The feeds seen run up to 8 MiB.
	longFeedBytes = 9 << 20
	// feedTimeout ends a feed that dribbles; what was read by then still counts.
	feedTimeout = 20 * time.Second
	// maxText bounds a title, maxURL an address and maxID an episode's guid.
	maxText = 300
	maxURL  = 2048
	maxID   = 200
	// maxDepth is deeper than a feed nests its elements, notes in HTML included. The decoder
	// keeps every element that is still open: 9 MiB of opening tags took 300 MiB.
	maxDepth = 100
	// maxNamespaces is more than a feed declares on one element. The decoder keeps each until
	// the element closes, and a hundred elements could hold half a million.
	maxNamespaces = 64

	userAgent = "SoundTap/1.0"
)

// ErrNoFeed: the address answers with something that is no podcast.
var ErrNoFeed = errors.New("no podcast at this address")

// errDepth: elements nested deeper than maxDepth.
var errDepth = errors.New("elements nested too deep")

// errNamespaces: an element declaring more than maxNamespaces.
var errNamespaces = errors.New("more namespaces than a feed declares")

// errAddress: a feed or an episode at an address a speaker does not fetch from.
var errAddress = errors.New("not a public web address")

// Episode is one episode of a show, as its feed lists it.
type Episode struct {
	// ID is the episode's guid, or its address where the feed gives none.
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url"`
	Art   string `json:"art,omitempty"`
	// Published is in milliseconds since 1970; 0 when the feed does not say.
	Published  int64 `json:"published,omitempty"`
	DurationMs int64 `json:"durationMs,omitempty"`
}

// Feed is a show with its newest episodes, the newest first.
type Feed struct {
	Name     string    `json:"name"`
	Art      string    `json:"art"`
	Episodes []Episode `json:"episodes"`
	// Moved is where the show says its feed is now (iTunes' new-feed-url), and At where this
	// one was read: the new address once the speaker went over to it (Service.Feed).
	Moved string `json:"-"`
	At    string `json:"-"`
}

// CheckURL accepts an http(s) address on the public internet, by what the text says. The
// transport checks the address each hop really connects to.
func CheckURL(raw string) error {
	if len(raw) > maxURL {
		return errAddress
	}

	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
		return errAddress
	}

	if ip := net.ParseIP(parsed.Hostname()); ip != nil && !safehttp.PublicIP(ip) {
		return errAddress
	}

	return nil
}

// fetchFeed reads the newest episodes of the show at address.
func fetchFeed(ctx context.Context, client *http.Client, address string) (Feed, error) {
	err := CheckURL(address)
	if err != nil {
		return Feed{}, err
	}

	ctx, cancel := context.WithTimeout(ctx, feedTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, http.NoBody)
	if err != nil {
		return Feed{}, fmt.Errorf("feed: %w", safehttp.HidePrivateURL(err))
	}

	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/rss+xml, application/xml;q=0.9, */*;q=0.5")

	resp, err := safehttp.Do(ctx, client, req)
	if err != nil {
		return Feed{}, fmt.Errorf("feed: %w", safehttp.HidePrivateURL(err))
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return Feed{}, safehttp.HTTPStatusError{URL: safehttp.LogPrivateURL(address), Status: resp.StatusCode}
	}

	return parseFeed(resp.Body)
}

// imageTag is a picture: iTunes' own, or RSS's.
const imageTag = "image"

// feedParser walks a feed token by token, so it never holds more than the episodes it keeps
// and the one element it is in.
type feedParser struct {
	dec  *xml.Decoder
	feed Feed
	// rising counts the episodes newer than the one before them, less those older: above
	// zero the feed lists its oldest episode first.
	rising int
	last   int64
	// depth is how many elements are open.
	depth int
}

// parseFeed reads the newest episodes from an RSS feed. A feed cut short, by its size, the
// time or a mistake in it, still gives the episodes before the cut.
func parseFeed(body io.Reader) (Feed, error) {
	dec := xml.NewDecoder(&tagLimit{src: io.LimitReader(body, longFeedBytes)})
	dec.Strict = false
	dec.Entity = xml.HTMLEntity
	// A feed names its encoding once. The decoder asks for every declaration it meets, and
	// each reader would go on top of the last: every byte above ASCII doubles or triples
	// again, and a feed of a kilobyte fills the memory.
	declared := false
	dec.CharsetReader = func(label string, input io.Reader) (io.Reader, error) {
		if declared {
			return nil, fmt.Errorf("%w: a second encoding", ErrNoFeed)
		}

		declared = true

		return charsetReader(label, input)
	}
	// Notes in HTML outside CDATA leave these open, and each would count as nested deeper.
	dec.AutoClose = []string{"br", "hr", "img"}

	parser := &feedParser{dec: dec}
	err := parser.read()

	if len(parser.feed.Episodes) == 0 {
		if err == nil || errors.Is(err, io.EOF) {
			err = ErrNoFeed
		}

		return Feed{}, err
	}

	parser.ownIDs()
	parser.newestFirst()

	return parser.feed, nil
}

// read goes through the feed until it ends or holds what is needed.
func (p *feedParser) read() error {
	inChannel := false

	for !p.enough() {
		token, err := p.token()
		if err != nil {
			return err
		}

		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}

		switch {
		case start.Name.Local == "channel":
			inChannel = true
		case !inChannel:
			// rss itself, or a page that is no feed.
		case start.Name.Local == "item":
			err = p.item()
		default:
			err = p.channelField(start)
		}

		if err != nil {
			return err
		}
	}

	return nil
}

// enough says whether the rest of the feed can stay unread.
func (p *feedParser) enough() bool {
	if p.rising > 0 {
		return false
	}

	return len(p.feed.Episodes) >= maxEpisodes || (len(p.feed.Episodes) > 0 && p.dec.InputOffset() > feedBytes)
}

// channelField takes the show's own name and picture, and where its feed moved to.
func (p *feedParser) channelField(start xml.StartElement) error {
	switch {
	case start.Name.Local == "title" && p.feed.Name == "":
		text, err := p.text()
		p.feed.Name = clip(text)

		return err
	case start.Name.Local == imageTag && attr(start, "href") != "":
		p.feed.Art = pictureURL(attr(start, "href"))

		return p.skip()
	case start.Name.Local == imageTag:
		return p.rssImage()
	case start.Name.Local == "new-feed-url":
		text, err := p.text()
		p.feed.Moved = text

		return err
	default:
		return p.skip()
	}
}

// rssImage reads RSS's own <image><url>, which counts where iTunes' picture is missing.
func (p *feedParser) rssImage() error {
	return p.children(func(start xml.StartElement) error {
		if start.Name.Local != "url" || p.feed.Art != "" {
			return p.skip()
		}

		text, err := p.text()
		p.feed.Art = pictureURL(text)

		return err
	})
}

// item reads one episode and keeps it if a speaker can play it.
func (p *feedParser) item() error {
	var episode Episode

	err := p.children(func(start xml.StartElement) error {
		return p.itemField(start, &episode)
	})
	if err != nil {
		return err
	}

	if episode.URL == "" {
		return nil
	}

	if episode.ID == "" {
		episode.ID = episode.URL
	}

	episode.ID = shortID(episode.ID)
	p.keep(&episode)

	return nil
}

func (p *feedParser) itemField(start xml.StartElement, episode *Episode) error {
	switch start.Name.Local {
	case "title":
		// iTunes' own title repeats the episode's; the first one stays.
		text, err := p.text()
		if episode.Title == "" {
			episode.Title = clip(text)
		}

		return err
	case "guid":
		text, err := p.text()
		episode.ID = text

		return err
	case "pubDate":
		text, err := p.text()
		episode.Published = published(text)

		return err
	case "duration":
		text, err := p.text()
		episode.DurationMs = duration(text).Milliseconds()

		return err
	case "enclosure":
		if episode.URL == "" && playable(attr(start, "type")) && CheckURL(attr(start, "url")) == nil {
			episode.URL = attr(start, "url")
		}
	case imageTag:
		episode.Art = pictureURL(attr(start, "href"))
	default: // notes, links and other programs' fields
	}

	return p.skip()
}

// keep adds an episode, dropping the first one of a feed that lists its oldest first, and the
// same episode listed twice.
func (p *feedParser) keep(episode *Episode) {
	same := func(kept Episode) bool { return kept.ID == episode.ID && kept.URL == episode.URL }
	if slices.ContainsFunc(p.feed.Episodes, same) {
		return
	}

	if episode.Published > 0 && p.last > 0 {
		switch {
		case episode.Published > p.last:
			p.rising++
		case episode.Published < p.last:
			p.rising--
		default: // two at once say nothing
		}
	}

	if episode.Published > 0 {
		p.last = episode.Published
	}

	if len(p.feed.Episodes) >= maxEpisodes {
		p.feed.Episodes = slices.Delete(p.feed.Episodes, 0, 1)
	}

	p.feed.Episodes = append(p.feed.Episodes, *episode)
}

// ownIDs gives each episode an id of its own: the page plays and remembers an episode by its
// id, and some feeds give several one guid. Those all go by their address, so a new one does
// not take the place of the one that held the guid before it.
func (p *feedParser) ownIDs() {
	count := make(map[string]int, len(p.feed.Episodes))
	for _, e := range p.feed.Episodes {
		count[e.ID]++
	}

	seen := make(map[string]bool, len(p.feed.Episodes))
	episodes := p.feed.Episodes[:0]

	for _, episode := range p.feed.Episodes {
		if count[episode.ID] > 1 {
			episode.ID = shortID(episode.URL)
		}

		if !seen[episode.ID] {
			seen[episode.ID] = true
			episodes = append(episodes, episode)
		}
	}

	p.feed.Episodes = episodes
}

// newestFirst puts the episodes in order. Without a date on every one the feed's own order
// is all there is.
func (p *feedParser) newestFirst() {
	for i := range p.feed.Episodes {
		if p.feed.Episodes[i].Published == 0 {
			return
		}
	}

	slices.SortStableFunc(p.feed.Episodes, func(a, b Episode) int {
		return cmp.Compare(b.Published, a.Published)
	})
}

// children calls field for every element directly inside the current one.
func (p *feedParser) children(field func(xml.StartElement) error) error {
	for {
		token, err := p.token()
		if err != nil {
			return err
		}

		switch element := token.(type) {
		case xml.StartElement:
			err = field(element)
			if err != nil {
				return err
			}
		case xml.EndElement:
			return nil
		default: // the space between them
		}
	}
}

// text is the current element's text, cut to what an address needs.
func (p *feedParser) text() (string, error) {
	var out strings.Builder

	for depth := 1; depth > 0; {
		token, err := p.token()
		if err != nil {
			return "", err
		}

		switch element := token.(type) {
		case xml.StartElement:
			depth++
		case xml.EndElement:
			depth--
		case xml.CharData:
			if out.Len() < maxURL {
				_, _ = out.Write(element[:min(len(element), maxURL)])
			}
		default: // a comment
		}
	}

	return strings.TrimSpace(strings.ToValidUTF8(out.String(), "")), nil
}

// skip reads past the rest of the current element.
func (p *feedParser) skip() error {
	for depth := 1; depth > 0; {
		token, err := p.token()
		if err != nil {
			return err
		}

		switch token.(type) {
		case xml.StartElement:
			depth++
		case xml.EndElement:
			depth--
		default: // what is inside
		}
	}

	return nil
}

// token is the decoder's next token, until elements are nested deeper than maxDepth.
func (p *feedParser) token() (xml.Token, error) {
	token, err := p.dec.Token()
	if err != nil {
		return nil, fmt.Errorf("feed: %w", err)
	}

	switch element := token.(type) {
	case xml.StartElement:
		p.depth++
		if p.depth > maxDepth {
			return nil, fmt.Errorf("feed: %w", errDepth)
		}

		if namespaces(&element) > maxNamespaces {
			return nil, fmt.Errorf("feed: %w", errNamespaces)
		}
	case xml.EndElement:
		p.depth--
	default: // text, a comment
	}

	return token, nil
}

// namespaces counts the namespaces start declares.
func namespaces(start *xml.StartElement) int {
	count := 0

	for _, a := range start.Attr {
		if a.Name.Space == "xmlns" || a.Name.Space == "" && a.Name.Local == "xmlns" {
			count++
		}
	}

	return count
}

func attr(start xml.StartElement, name string) string {
	for _, a := range start.Attr {
		if a.Name.Local == name {
			return strings.TrimSpace(a.Value)
		}
	}

	return ""
}

// playable: an enclosure of this type has sound for the speaker. Feeds that leave the type
// out, or call it a stream of bytes, mean audio.
func playable(kind string) bool {
	return !strings.HasPrefix(kind, "video/") && !strings.HasPrefix(kind, "image/") &&
		!strings.HasPrefix(kind, "text/") && kind != "application/pdf"
}

// pictureURL is a picture's address when a page can show it, else nothing.
func pictureURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if CheckURL(raw) != nil {
		return ""
	}

	return raw
}

// shortID keeps an episode's guid, or the hash of one longer than a list wants to hold.
func shortID(id string) string {
	if len(id) <= maxID {
		return id
	}

	sum := sha256.Sum256([]byte(id))

	return hex.EncodeToString(sum[:])
}

// clip cuts a title to what a list shows.
func clip(text string) string {
	if utf8.RuneCountInString(text) <= maxText {
		return text
	}

	return string([]rune(text)[:maxText])
}

// rfc822Zone is the offset of a zone RFC 822 names besides UT and GMT, which Go reads. Go takes
// a name it does not know where it runs for UTC, and the speaker knows none: a New York episode
// out at 20:00 on New Year's Eve came out on the 31st, five hours early.
func rfc822Zone(name string) (string, bool) {
	switch strings.ToUpper(name) {
	case "EDT":
		return "-0400", true
	case "EST", "CDT":
		return "-0500", true
	case "CST", "MDT":
		return "-0600", true
	case "MST", "PDT":
		return "-0700", true
	case "PST":
		return "-0800", true
	case "Z":
		return "+0000", true
	default:
		return "", false
	}
}

// numericZone is text with an RFC 822 zone name at its end written as a number.
func numericZone(text string) string {
	cut := strings.LastIndexByte(text, ' ')
	if offset, named := rfc822Zone(text[cut+1:]); named && cut > 0 {
		return text[:cut+1] + offset
	}

	return text
}

// published reads an RSS date; feeds that write another kind go without one. One without a
// zone is read as UTC, which is at most hours off: without a date at all, one such episode
// leaves the whole feed in its own order (newestFirst).
func published(text string) int64 {
	text = numericZone(strings.TrimSpace(text))

	when, err := mail.ParseDate(text)
	if err == nil {
		return when.UnixMilli()
	}

	for _, layout := range []string{
		time.RFC3339, "Mon, 2 Jan 2006 15:04 MST", "2006-01-02 15:04:05", time.DateOnly,
		"Mon, 2 Jan 2006 15:04:05", "Mon, 2 Jan 2006 15:04", "2006-01-02T15:04:05",
	} {
		when, err = time.Parse(layout, text)
		if err == nil {
			return when.UnixMilli()
		}
	}

	return 0
}

// duration reads iTunes' duration: seconds, or minutes and hours before them with colons.
func duration(text string) time.Duration {
	const (
		perStep  = 60
		maxParts = 3
	)

	// 64 bits: a million hours of seconds does not fit the speaker's 32-bit int.
	var total int64

	parts := strings.Split(text, ":")
	if len(parts) > maxParts {
		return 0
	}

	for _, part := range parts {
		whole, _, _ := strings.Cut(strings.TrimSpace(part), ".")

		n, err := strconv.Atoi(whole)
		if err != nil || n < 0 || n > 1e6 {
			return 0
		}

		total = total*perStep + int64(n)
	}

	return time.Duration(total) * time.Second
}

// charsetReader reads the old one-byte encodings some feeds still come in. Go's decoder
// itself reads UTF-8 only.
func charsetReader(label string, input io.Reader) (io.Reader, error) {
	switch strings.ToLower(label) {
	case "utf-8", "utf8", "us-ascii", "ascii":
		return input, nil
	case "iso-8859-1", "latin1", "iso-8859-15", "windows-1252", "cp1252":
		return &latin1Reader{src: input}, nil
	default:
		return nil, fmt.Errorf("%w: encoding %q", ErrNoFeed, label)
	}
}

// cp1252 is what Windows-1252 has where ISO-8859-1 has its second row of control codes:
// the curly quotes, the dashes and the euro sign. A feed that says ISO-8859-1 means these
// too, as a browser reads it. The five bytes Windows-1252 leaves open stay as they are.
//
//nolint:gochecknoglobals // a constant table
var cp1252 = [...]rune{
	0x20AC, 0x0081, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021,
	0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0x008D, 0x017D, 0x008F,
	0x0090, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014,
	0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0x009D, 0x017E, 0x0178,
}

// cp1252From is the first byte cp1252 is for.
const cp1252From = 0x80

// latin1Reader turns ISO-8859-1 and Windows-1252 into UTF-8.
type latin1Reader struct {
	src io.Reader
	buf []byte // read, not handed out yet
}

func (r *latin1Reader) Read(out []byte) (int, error) {
	if len(r.buf) == 0 {
		const chunk = 4096

		raw := make([]byte, chunk)

		n, err := r.src.Read(raw)
		for _, b := range raw[:n] {
			char := rune(b)
			if b >= cp1252From && int(b-cp1252From) < len(cp1252) {
				char = cp1252[b-cp1252From]
			}

			r.buf = utf8.AppendRune(r.buf, char)
		}

		if len(r.buf) == 0 {
			return 0, err //nolint:wrapcheck // io.EOF must reach the decoder as it is
		}
	}

	n := copy(out, r.buf)
	r.buf = r.buf[n:]

	return n, nil
}
