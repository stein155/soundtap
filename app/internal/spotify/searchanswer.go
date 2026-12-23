// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package spotify

import (
	"encoding/binary"
	"errors"
	"strconv"
	"strings"
	"time"
)

// errAnswer is a search answer that does not read as one.
var errAnswer = errors.New("unreadable search answer")

// searchHit is one search result of any kind.
type searchHit struct {
	uri, name, artwork string

	artists     []Ref
	album       *Ref
	duration    time.Duration
	artistNames string // an album's artists as one line, for when they come without a URI
	albumType   uint64
	year        uint64
	owner       string
	total       int
}

func (h *searchHit) asTrack() Track {
	return Track{
		URI: h.uri, Name: h.name, Artists: h.artists, Album: h.album, Artwork: h.artwork,
		DurationMs: int(h.duration.Milliseconds()),
	}
}

func (h *searchHit) asAlbum() Album {
	album := Album{URI: h.uri, Name: h.name, Artists: h.artists, Artwork: h.artwork}
	if len(album.Artists) == 0 && h.artistNames != "" {
		album.Artists = []Ref{{Name: h.artistNames}}
	}

	if h.year > 0 {
		album.ReleaseDate = strconv.FormatUint(h.year, 10)
	}

	return album
}

func (h *searchHit) asPlaylist() Playlist {
	return Playlist{URI: h.uri, Name: h.name, Owner: h.owner, Artwork: h.artwork, Total: h.total}
}

// The numbers of the fields that are read. The answer is a list of entities; an entity has
// one more message in it with what only its kind has.
const (
	answerEntity = 1

	entityURI, entityName, entityImage              = 1, 2, 3
	entityTrack, entityAlbum, entityPlaylist        = 5, 6, 7
	trackAlbum, trackArtist, trackDuration          = 3, 4, 18
	albumArtistNames, albumType, albumYear          = 1, 2, 3
	albumArtist                                     = 7
	playlistTracks, playlistOwner                   = 3, 5
	relatedURI, relatedName                         = 1, 2
	durationSeconds, durationNanos                  = 1, 2
	albumTypeAudiobook, albumTypePodcast     uint64 = 5, 6
)

// readHits reads the entities of one kind from a search answer, each once. Anything else in
// it is skipped: Spotify adds fields and kinds without notice.
func readHits(body []byte, kind string) ([]searchHit, error) {
	hits := []searchHit{}
	seen := map[string]bool{}

	err := eachField(body, func(field wireField) error {
		if field.number != answerEntity || field.data == nil {
			return nil
		}

		hit, err := readHit(field.data)
		if err != nil {
			return err
		}

		if hit.name == "" || kindOf(hit.uri) != kind || seen[hit.uri] || len(hits) == searchLimit ||
			hit.albumType == albumTypeAudiobook || hit.albumType == albumTypePodcast {
			return nil
		}

		seen[hit.uri] = true

		hits = append(hits, hit)

		return nil
	})
	if err != nil {
		return nil, err
	}

	return hits, nil
}

func kindOf(uri string) string {
	kind, _, ok := ParseURI(uri)
	if !ok {
		return ""
	}

	return kind
}

func readHit(body []byte) (searchHit, error) {
	hit := searchHit{artists: []Ref{}}

	err := eachField(body, func(field wireField) error {
		switch field.number {
		case entityURI:
			hit.uri = playlistURI(field.text())
		case entityName:
			hit.name = field.text()
		case entityImage:
			hit.artwork = artworkFromImage(field.text())
		case entityTrack:
			return eachField(field.data, hit.readTrack)
		case entityAlbum:
			return eachField(field.data, hit.readAlbum)
		case entityPlaylist:
			return eachField(field.data, hit.readPlaylist)
		default:
		}

		return nil
	})

	return hit, err
}

func (h *searchHit) readTrack(field wireField) error {
	switch field.number {
	case trackAlbum:
		album, err := readRef(field.data)
		if err != nil {
			return err
		}

		if kindOf(album.URI) == kindAlbum {
			h.album = &album
		}
	case trackArtist:
		return h.readArtist(field)
	case trackDuration:
		return eachField(field.data, func(part wireField) error {
			switch part.number {
			case durationSeconds:
				h.duration += time.Duration(min(part.value, maxTrackSeconds)) * time.Second
			case durationNanos:
				h.duration += time.Duration(min(part.value, uint64(time.Second)))
			default:
			}

			return nil
		})
	default:
	}

	return nil
}

// maxTrackSeconds caps the length of a track, so a wrong one cannot overflow.
const maxTrackSeconds = 24 * 60 * 60

func (h *searchHit) readAlbum(field wireField) error {
	switch field.number {
	case albumArtistNames:
		h.artistNames = field.text()
	case albumType:
		h.albumType = field.value
	case albumYear:
		if field.value <= maxYear {
			h.year = field.value
		}
	case albumArtist:
		return h.readArtist(field)
	default:
	}

	return nil
}

// maxYear is the last year of four digits.
const maxYear = 9999

func (h *searchHit) readPlaylist(field wireField) error {
	switch field.number {
	case playlistTracks:
		if field.value <= maxPlaylistTracks {
			h.total = int(field.value)
		}
	case playlistOwner:
		h.owner = field.text()
	default:
	}

	return nil
}

// maxPlaylistTracks is above the most tracks a playlist can hold (10,000).
const maxPlaylistTracks = 1_000_000

func (h *searchHit) readArtist(field wireField) error {
	artist, err := readRef(field.data)
	if err == nil && artist.Name != "" && kindOf(artist.URI) == kindArtist {
		h.artists = append(h.artists, artist)
	}

	return err
}

func readRef(body []byte) (Ref, error) {
	var ref Ref

	err := eachField(body, func(field wireField) error {
		switch field.number {
		case relatedURI:
			ref.URI = field.text()
		case relatedName:
			ref.Name = field.text()
		default:
		}

		return nil
	})

	return ref, err
}

// playlistURI drops the owner some playlists still have in their URI:
// spotify:user:<owner>:playlist:<id>.
func playlistURI(uri string) string {
	if at := strings.Index(uri, ":playlist:"); at > 0 {
		return "spotify" + uri[at:]
	}

	return uri
}

// artworkFromImage takes an image as a search names it: a spotify:image: URI or an i.scdn.co
// URL. A mosaic of four covers and anything else are dropped.
func artworkFromImage(image string) string {
	if id, ok := strings.CutPrefix(image, "spotify:image:"); ok {
		return artworkPath(id)
	}

	return artworkFromURL(image)
}

// ---- protobuf wire format ------------------------------------------------------------

// wireField is one field of a protobuf message: value for a number, data for a string or a
// message inside it.
type wireField struct {
	number uint64
	value  uint64
	data   []byte
}

func (f wireField) text() string { return strings.ToValidUTF8(string(f.data), "") }

const (
	wireVarint, wireFixed64, wireBytes, wireFixed32 = 0, 1, 2, 5
	wireTypeBits                                    = 3
	wireTypeMask                                    = 1<<wireTypeBits - 1
	fixed64Size, fixed32Size                        = 8, 4
)

// eachField calls read for every field of a protobuf message. Reading the few fields a
// search result needs takes these lines; the protobuf module would add to a binary that
// has to fit the speaker's flash.
func eachField(body []byte, read func(wireField) error) error {
	for len(body) > 0 {
		tag, used := binary.Uvarint(body)
		if used <= 0 || tag>>wireTypeBits == 0 {
			return errAnswer
		}

		body = body[used:]
		field := wireField{number: tag >> wireTypeBits}

		var size uint64

		switch tag & wireTypeMask {
		case wireVarint:
			field.value, used = binary.Uvarint(body)
			if used <= 0 {
				return errAnswer
			}

			size = uint64(used)
		case wireBytes:
			size, used = binary.Uvarint(body)
			if used <= 0 || size > uint64(len(body[used:])) {
				return errAnswer
			}

			body = body[used:]
			field.data = body[:size]
		case wireFixed64:
			size = fixed64Size
		case wireFixed32:
			size = fixed32Size
		default:
			return errAnswer
		}

		if size > uint64(len(body)) {
			return errAnswer
		}

		err := read(field)
		if err != nil {
			return err
		}

		body = body[size:]
	}

	return nil
}
