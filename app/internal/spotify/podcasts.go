// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package spotify

import (
	"cmp"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Spotify's own podcasts: its shows and their episodes. They are not SoundTap's podcasts
// (internal/podcasts), which come from the shows' own feeds.
//
// Spotify's client API no longer answers a show or an episode as JSON (/metadata/4/show
// is 502 for this session), so both come as protobuf over the session's own channel
// (hm://metadata/4/...). The shows the user follows are a set in their collection, which
// only a POST reads: librespot's /shows route sends it (os/package/soundtap-librespot).

const (
	kindShow    = "show"
	kindEpisode = "episode"

	// showFresh is how long a show's episode list is reused: a show gets new episodes,
	// unlike an album.
	showFresh = 10 * time.Minute
	// maxShowPages bounds how many pages of followed shows are read (200 each).
	maxShowPages = 5
)

// Show is a Spotify podcast.
type Show struct {
	URI         string    `json:"uri"`
	Name        string    `json:"name"`
	Publisher   string    `json:"publisher,omitempty"`
	Artwork     string    `json:"artwork,omitempty"`
	Description string    `json:"description,omitempty"`
	Total       int       `json:"total,omitempty"` // every episode; Episodes may be one page of them
	Episodes    []Episode `json:"episodes,omitempty"`
}

// Episode is one episode of a Spotify podcast.
type Episode struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Show        *Ref   `json:"show,omitempty"`
	Artwork     string `json:"artwork,omitempty"`
	Description string `json:"description,omitempty"`
	ReleaseDate string `json:"releaseDate,omitempty"` // YYYY-MM-DD, or less when Spotify has less
	DurationMs  int    `json:"durationMs"`
	Explicit    bool   `json:"explicit,omitempty"`
}

// uriID returns the id of spotify:<kind>:<id>, for any kind of item.
func uriID(uri, kind string) (string, bool) {
	id, ok := strings.CutPrefix(uri, "spotify:"+kind+":")

	return id, ok && ValidID(id)
}

// ---- metadata wire format (only the fields we use) ----------------------------------

// The field numbers of Spotify's metadata.proto that are read.
const (
	metaGID, metaName = 1, 2

	showDescription, showPublisher, showCover, showEpisode = 64, 66, 69, 70

	episodeDuration, episodeDescription, episodeDate = 7, 64, 66
	episodeCover, episodeExplicit, episodeShow       = 68, 70, 71

	imageGroupImage, imageFileID, imageSize = 1, 1, 2
	dateYear, dateMonth, dateDay            = 1, 2, 3
)

// msPerSecond bounds an episode's length in milliseconds by maxTrackSeconds.
const msPerSecond = 1000

// imageSizeDefault is the 600 px image, the one a list shows.
const imageSizeDefault = 0

// showMeta is a show as the metadata service has it.
type showMeta struct {
	show     Show
	episodes []string // ids, newest first
	at       time.Time
}

// zigzag decodes a protobuf sint32 or sint64.
func zigzag(v uint64) int64 { return int64(v>>1) ^ -int64(v&1) }

// gidURI is the URI of a 16-byte gid.
func gidURI(kind string, gid []byte) string {
	if len(gid) != gidBytes {
		return ""
	}

	return uriOf(kind, hex.EncodeToString(gid))
}

// gidBytes is how long a gid is.
const gidBytes = 16

// readCover picks the default image of an image group, or its first.
func readCover(body []byte) (string, error) {
	first, chosen := "", ""

	err := eachField(body, func(field wireField) error {
		if field.number != imageGroupImage || chosen != "" {
			return nil
		}

		var (
			fileID string
			size   uint64
		)

		err := eachField(field.data, func(part wireField) error {
			switch part.number {
			case imageFileID:
				fileID = hex.EncodeToString(part.data)
			case imageSize:
				size = part.value
			default:
			}

			return nil
		})
		if err != nil {
			return err
		}

		first = cmp.Or(first, fileID)
		if size == imageSizeDefault {
			chosen = fileID
		}

		return nil
	})

	return artworkPath(cmp.Or(chosen, first)), err
}

// readDate reads a metadata Date as YYYY-MM-DD, or as much of it as is there.
func readDate(body []byte) (string, error) {
	var year, month, day int64

	err := eachField(body, func(field wireField) error {
		switch field.number {
		case dateYear:
			year = zigzag(field.value)
		case dateMonth:
			month = zigzag(field.value)
		case dateDay:
			day = zigzag(field.value)
		default:
		}

		return nil
	})

	const monthsInYear, daysInMonth = 12, 31

	switch {
	case err != nil || year < 1 || year > maxYear:
		return "", err
	case month < 1 || month > monthsInYear:
		return fmt.Sprintf("%04d", year), nil
	case day < 1 || day > daysInMonth:
		return fmt.Sprintf("%04d-%02d", year, month), nil
	default:
		return fmt.Sprintf("%04d-%02d-%02d", year, month, day), nil
	}
}

// readShow reads a metadata Show: its name and picture, and its episodes' ids.
func readShow(body []byte) (showMeta, error) {
	var meta showMeta

	err := eachField(body, func(field wireField) error {
		var err error

		switch field.number {
		case metaGID:
			meta.show.URI = gidURI(kindShow, field.data)
		case metaName:
			meta.show.Name = field.text()
		case showDescription:
			meta.show.Description = field.text()
		case showPublisher:
			meta.show.Publisher = field.text()
		case showCover:
			meta.show.Artwork, err = readCover(field.data)
		case showEpisode:
			err = eachField(field.data, func(part wireField) error {
				if part.number == metaGID && len(part.data) == gidBytes {
					meta.episodes = append(meta.episodes, b62ID(hex.EncodeToString(part.data)))
				}

				return nil
			})
		default:
		}

		return err
	})
	if err == nil && (meta.show.URI == "" || meta.show.Name == "") {
		err = errAnswer
	}

	meta.show.Total = len(meta.episodes)

	return meta, err
}

// readEpisode reads a metadata Episode.
func readEpisode(body []byte) (Episode, error) {
	var episode Episode

	err := eachField(body, func(field wireField) error {
		var err error

		switch field.number {
		case metaGID:
			episode.URI = gidURI(kindEpisode, field.data)
		case metaName:
			episode.Name = field.text()
		case episodeDuration:
			episode.DurationMs = int(min(max(zigzag(field.value), 0), maxTrackSeconds*msPerSecond))
		case episodeDescription:
			episode.Description = field.text()
		case episodeDate:
			episode.ReleaseDate, err = readDate(field.data)
		case episodeCover:
			episode.Artwork, err = readCover(field.data)
		case episodeExplicit:
			episode.Explicit = field.value != 0
		case episodeShow:
			episode.Show, err = readShowRef(field.data)
		default:
		}

		return err
	})
	if err == nil && (episode.URI == "" || episode.Name == "") {
		err = errAnswer
	}

	return episode, err
}

// readShowRef reads the show an episode names: its gid and name.
func readShowRef(body []byte) (*Ref, error) {
	var ref Ref

	err := eachField(body, func(field wireField) error {
		switch field.number {
		case metaGID:
			ref.URI = gidURI(kindShow, field.data)
		case metaName:
			ref.Name = field.text()
		default:
		}

		return nil
	})
	if ref.URI == "" {
		return nil, err
	}

	return &ref, err
}

// The field numbers of a collection page: its items, each a URI with the time it was
// added, and the token of the next page.
const (
	pageItem, pageNext                = 1, 2
	itemURI, itemAddedAt, itemRemoved = 1, 2, 3
)

// followedShow is one show in the collection.
type followedShow struct {
	id      string
	addedAt uint64
}

// readShowsPage reads one page of the followed shows and the next page's token.
func readShowsPage(body []byte) ([]followedShow, string, error) {
	var (
		shows []followedShow
		next  string
	)

	err := eachField(body, func(field wireField) error {
		switch field.number {
		case pageItem:
			var (
				item    followedShow
				removed bool
			)

			err := eachField(field.data, func(part wireField) error {
				switch part.number {
				case itemURI:
					// uriID hands back text also for what is no show's URI or no id: only a show's id is kept.
					if id, ok := uriID(part.text(), kindShow); ok {
						item.id = id
					}
				case itemAddedAt:
					item.addedAt = part.value
				case itemRemoved:
					removed = part.value != 0
				default:
				}

				return nil
			})
			if err == nil && item.id != "" && !removed {
				shows = append(shows, item)
			}

			return err
		case pageNext:
			next = field.text()
		default:
		}

		return nil
	})

	return shows, next, err
}

// ---- fetching -----------------------------------------------------------------------

// mercury GETs an hm:// URI over the session's own channel through librespot.
func (c *Client) mercury(ctx context.Context, uri string) ([]byte, error) {
	return c.ctl(ctx, http.MethodGet, "/mercury", url.Values{uriParam: {uri}})
}

func (c *Client) showMeta(ctx context.Context, showID string) (showMeta, error) {
	if cached, ok := c.cache.get("s:" + showID); ok {
		if meta, isShow := cached.(showMeta); isShow && time.Since(meta.at) < showFresh {
			return meta, nil
		}
	}

	body, err := c.mercury(ctx, "hm://metadata/4/show/"+hexID(showID))
	if err != nil {
		return showMeta{}, err
	}

	meta, err := readShow(body)
	if err != nil {
		return showMeta{}, fmt.Errorf("%w: show: %w", ErrUnavailable, err)
	}

	meta.at = time.Now()
	c.cache.put("s:"+showID, meta)

	return meta, nil
}

func (c *Client) episodeMeta(ctx context.Context, episodeID string) (Episode, error) {
	if cached, ok := c.cache.get("e:" + episodeID); ok {
		if episode, isEpisode := cached.(Episode); isEpisode {
			return episode, nil
		}
	}

	body, err := c.mercury(ctx, "hm://metadata/4/episode/"+hexID(episodeID))
	if err != nil {
		return Episode{}, err
	}

	episode, err := readEpisode(body)
	if err != nil {
		return Episode{}, fmt.Errorf("%w: episode: %w", ErrUnavailable, err)
	}

	c.cache.put("e:"+episodeID, episode)

	return episode, nil
}

// ---- catalogue ------------------------------------------------------------------------

// Show returns a show and one page of its episodes, newest first, and the offset of the
// next page. A list leaves the episodes' descriptions out: Episode has them.
func (c *Client) Show(ctx context.Context, showID string, offset int) (Show, int, error) {
	if !ValidID(showID) || offset < 0 {
		return Show{}, 0, ErrInvalid
	}

	meta, err := c.showMeta(ctx, showID)
	if err != nil {
		return Show{}, 0, err
	}

	out := meta.show
	// Clamp before adding: offset comes from the query string.
	offset = min(offset, len(meta.episodes))
	page := meta.episodes[offset:min(offset+pageSize, len(meta.episodes))]

	out.Episodes, err = each(ctx, page, func(ctx context.Context, episodeID string) (Episode, error) {
		episode, fetchErr := c.episodeMeta(ctx, episodeID)
		episode.Description = ""

		return episode, fetchErr
	})
	if err != nil {
		return Show{}, 0, err
	}

	return out, nextOf(offset, len(page), len(meta.episodes)), nil
}

// Episode returns one episode, with its description.
func (c *Client) Episode(ctx context.Context, episodeID string) (Episode, error) {
	if !ValidID(episodeID) {
		return Episode{}, ErrInvalid
	}

	return c.episodeMeta(ctx, episodeID)
}

// ErrCutShort is a list that its deadline ended before it was read whole. The session was
// there: asking again, with what was read kept, can bring the rest.
var ErrCutShort = errors.New("spotify_list_cut_short")

// FollowedShows returns the shows the user follows, the latest followed first, without
// their descriptions or episodes. A list that ctx ended in the middle of is ErrCutShort, not
// the shows read until then: the page would show it as all there is.
func (c *Client) FollowedShows(ctx context.Context) ([]Show, error) {
	shows, err := c.showsFollowed(ctx)
	if err != nil && ctx.Err() != nil {
		// A request the deadline ended reads as a receiver that is not there; it was.
		return nil, fmt.Errorf("%w: %w", ErrCutShort, err)
	}

	return shows, err
}

func (c *Client) showsFollowed(ctx context.Context) ([]Show, error) {
	var (
		followed []followedShow
		token    string
	)

	for page := 1; ; page++ {
		query := url.Values{}
		if token != "" {
			query.Set("token", token)
		}

		body, err := c.ctl(ctx, http.MethodGet, "/shows", query)
		if err != nil {
			return nil, err
		}

		shows, next, err := readShowsPage(body)
		if err != nil {
			return nil, fmt.Errorf("%w: followed shows: %w", ErrUnavailable, err)
		}

		followed = append(followed, shows...)

		if next == "" || next == token {
			break
		}

		if page == maxShowPages {
			slog.Info("spotify: more followed shows than are read", "pages", maxShowPages, "shows", len(followed))

			break
		}

		token = next
	}

	slices.SortStableFunc(followed, func(a, b followedShow) int { return cmp.Compare(b.addedAt, a.addedAt) })

	ids := make([]string, 0, len(followed))
	for _, show := range followed {
		// A show could be on two pages; it is listed once.
		if !slices.Contains(ids, show.id) {
			ids = append(ids, show.id)
		}
	}

	shows, err := each(ctx, ids, func(ctx context.Context, showID string) (Show, error) {
		meta, err := c.showMeta(ctx, showID)
		show := meta.show
		show.Description = ""

		return show, err
	})
	if err != nil {
		return nil, err
	}

	// each leaves out what failed, and a call the deadline ended fails like any other.
	if len(shows) < len(ids) && ctx.Err() != nil {
		return nil, fmt.Errorf("followed shows: %d of %d read: %w", len(shows), len(ids), ctx.Err())
	}

	return shows, nil
}
