// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

// Package mediaremote speaks the part of Apple's MediaRemote protocol (MRP) that the Apple
// Home tile and Control Center use to show and steer what a speaker plays from its own
// sources: device info, now-playing state, transport commands and volume.
//
// iOS sends MRP messages to an AirPlay receiver over a type-130 relay stream, and the
// receiver answers on the same stream. Each message is a protobuf ProtocolMessage; a run of
// them is concatenated, each prefixed with its length as a varint.
package mediaremote

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"math"
	"strconv"
)

// ProtocolMessage types.
const (
	TypeUnknown            = 0
	TypeSendCommand        = 1
	TypeSendCommandResult  = 2
	TypeGetState           = 3
	TypeSetState           = 4
	TypeDeviceInfo         = 15
	TypeClientUpdates      = 16
	TypeVolumeAvailability = 17
	TypePlaybackQueueReq   = 32
	TypeSetConnectionState = 38
	TypeSetNowPlayingClnt  = 46
	TypeSetNowPlayingPlyr  = 47
	TypeGetVolumeCapabs    = 62
	TypeGetVolume          = 49
	TypeGetVolumeResult    = 50
	TypeSetVolume          = 51
	TypeVolumeDidChange    = 52
	TypeVolumeCapabsChange = 64
	TypeUpdateOutputDevice = 65
)

// Extension field numbers on ProtocolMessage that carry each message's body.
const (
	extSendCommand        = 6
	extSendCommandResult  = 7
	extSetState           = 9
	extDeviceInfo         = 20
	extVolumeAvailability = 22
	extSetNowPlayingClnt  = 50
	extSetNowPlayingPlyr  = 51
	extGetVolumeResult    = 54
	extSetVolume          = 55
	extVolumeDidChange    = 56
	extVolumeCapabsChange = 68
	extUpdateOutputDevice = 69
)

// Command is a MediaRemote transport command.
type Command int

// The commands SoundTap acts on.
const (
	Play     Command = 1
	Pause    Command = 2
	Toggle   Command = 3
	Stop     Command = 4
	Next     Command = 5
	Previous Command = 6
	Seek     Command = 45 // SeekToPlaybackPosition
)

func (c Command) String() string {
	switch c {
	case Play:
		return "play"
	case Pause:
		return "pause"
	case Toggle:
		return "toggle"
	case Stop:
		return "stop"
	case Next:
		return "next"
	case Previous:
		return "previous"
	case Seek:
		return "seek"
	}

	return fmt.Sprintf("command %d", int(c))
}

// Message is one decoded message from iOS, with the fields SoundTap uses.
type Message struct {
	Type     int
	ID       string  // identifier; a reply carries it back
	Command  Command // TypeSendCommand
	Position float64 // TypeSendCommand Seek: seconds
	Volume   float32 // TypeSetVolume: 0..1
}

// Decode splits a run of length-prefixed messages.
func Decode(data []byte) ([]Message, error) {
	var out []Message

	for len(data) > 0 {
		size, head := binary.Uvarint(data)
		if head <= 0 || uint64(len(data)-head) < size {
			return out, errTruncated
		}

		message, err := decodeOne(data[head : head+int(size)])
		if err != nil {
			return out, err
		}

		out = append(out, message)
		data = data[head+int(size):]
	}

	return out, nil
}

func decodeOne(data []byte) (Message, error) {
	var out Message

	list, err := fields(data)
	if err != nil {
		return out, err
	}

	for _, fld := range list {
		switch fld.num {
		case 1:
			out.Type = int(fld.v)
		case 2:
			out.ID = string(fld.b)
		case extSendCommand:
			err = decodeCommand(fld.b, &out)
		case extSetVolume:
			err = decodeVolume(fld.b, &out)
		default:
		}

		if err != nil {
			return out, err
		}
	}

	return out, nil
}

func decodeCommand(data []byte, out *Message) error {
	list, err := fields(data)
	if err != nil {
		return err
	}

	for _, fld := range list {
		switch fld.num {
		case 1:
			out.Command = Command(fld.v)
		case 2: // options
			opts, err := fields(fld.b)
			if err != nil {
				return err
			}

			for _, opt := range opts {
				if opt.num == 9 && opt.wire == wireFixed64 { // playbackPosition
					out.Position = math.Float64frombits(opt.v)
				}
			}
		default:
		}
	}

	return nil
}

func decodeVolume(data []byte, out *Message) error {
	list, err := fields(data)
	if err != nil {
		return err
	}

	for _, fld := range list {
		if fld.num == 1 && fld.wire == wireFixed32 {
			out.Volume = math.Float32frombits(uint32(fld.v))
		}
	}

	return nil
}

// Device describes the speaker.
type Device struct {
	ID    string // stable unique identifier
	Name  string
	Model string
	Build string
}

// State is what the tile shows.
type State struct {
	Playing   bool
	Title     string
	Subtitle  string // the artist line
	Album     string
	Station   string  // a radio station's name; set means live
	Duration  float64 // seconds, 0 for live
	Elapsed   float64 // seconds
	Art       []byte  // JPEG or PNG
	ArtMIME   string
	ArtID     string // changes with the art
	ArtWidth  int    // pixels, 0 when unknown
	ArtHeight int
	Volume    float32
	CanSkip   bool
	CanSeek   bool
}

// The now-playing client and player the state is published under.
const (
	bundleID = "com.soundtap.speaker"
	appName  = "SoundTap"
	playerID = "MediaRemote-DefaultPlayer"
)

// frame appends one ProtocolMessage with its varint length.
func frame(out []byte, typ int, reqID string, ext int, body msg) []byte {
	var message msg

	message.varint(1, uint64(typ))

	if reqID != "" {
		message.str(2, reqID)
	}

	// errorCode NoError and a uniqueIdentifier of its own on every message, as airplay-esp32
	// sends them.
	message.varint(4, 0)
	message.str(85, newUUID())

	if ext != 0 {
		message.sub(ext, body)
	}

	out = binary.AppendUvarint(out, uint64(len(message)))

	return append(out, message...)
}

// DeviceInfo answers iOS's own DEVICE_INFO.
func DeviceInfo(reqID string, dev Device) []byte {
	var body msg

	body.str(1, dev.ID) // uniqueIdentifier
	body.str(2, dev.Name)
	body.str(3, "Speaker")                // localizedModelName
	body.str(4, dev.Build)                // systemBuildVersion
	body.str(5, "com.apple.mediaremoted") // applicationBundleIdentifier
	body.str(6, "1")                      // applicationBundleVersion
	body.varint(7, 1)                     // protocolVersion
	body.varint(8, 108)                   // lastSupportedMessageType
	body.flag(9)                          // supportsSystemPairing
	body.flag(10)                         // allowsPairing
	body.str(12, bundleID)                // systemMediaApplication
	body.flag(13)                         // supportsACL
	body.flag(14)                         // supportsSharedQueue
	body.varint(17, 2)                    // sharedQueueVersion
	body.str(19, dev.ID)                  // deviceUID
	body.varint(21, 7)                    // deviceClass: Accessory
	body.varint(22, 1)                    // logicalDeviceCount
	body.flag(29)                         // isGroupLeader
	body.flag(30)                         // isAirplayActive
	body.str(39, dev.Model)               // modelID

	return frame(nil, TypeDeviceInfo, reqID, extDeviceInfo, body)
}

func nowPlayingClient() msg {
	var client msg

	client.varint(1, 1) // processIdentifier
	client.str(2, bundleID)
	client.str(7, appName)

	return client
}

func playerPath(dev Device) msg {
	var origin, player, path msg

	origin.varint(1, 1) // Local
	origin.str(2, dev.Name)
	player.str(1, playerID)
	player.str(2, "Default Player")
	player.flag(3)
	path.sub(1, origin)
	path.sub(2, nowPlayingClient())
	path.sub(3, player)

	return path
}

// States sends the client, player, playback state and volume; reqID answers a request.
// now is the current time as CFAbsoluteTime (seconds since 2001-01-01 UTC).
func States(reqID string, dev Device, info *State, now float64) []byte {
	var client, player msg

	client.sub(1, nowPlayingClient())
	player.sub(1, playerPath(dev))

	out := frame(nil, TypeSetNowPlayingClnt, "", extSetNowPlayingClnt, client)
	out = frame(out, TypeSetNowPlayingPlyr, "", extSetNowPlayingPlyr, player)
	out = frame(out, TypeSetState, reqID, extSetState, setState(dev, info, now))

	out = frame(out, TypeVolumeAvailability, "", extVolumeAvailability, volumeAvailability())
	out = append(out, VolumeCapabilitiesChanged(dev)...)
	out = append(out, UpdateOutputDevice(dev, info.Volume)...)

	return append(out, VolumeChanged(info.Volume, dev)...)
}

// volumeAvailability says the speaker's volume can be set to a level. Relative steps (HID
// volume keys) are not handled, so they are not announced.
func volumeAvailability() msg {
	var avail msg

	avail.flag(1)
	avail.varint(2, 2) // Absolute

	return avail
}

// VolumeCapabilitiesChanged announces volume control for the speaker's output device, the
// message iOS keeps per output device next to the context-wide availability.
func VolumeCapabilitiesChanged(dev Device) []byte {
	var body msg

	body.sub(1, volumeAvailability())
	body.str(4, dev.ID) // outputDeviceUID

	return frame(nil, TypeVolumeCapabsChange, "", extVolumeCapabsChange, body)
}

// UpdateOutputDevice describes the speaker as the output device iOS routes to. iOS keeps the
// volume level, whether it can be set and how (volumeCapabilities, Absolute = 2) per output
// device descriptor; without it the Home tile draws its volume bar without a knob.
func UpdateOutputDevice(dev Device, volume float32) []byte {
	var desc, body msg

	desc.str(1, dev.Name)
	desc.str(2, dev.ID) // uniqueIdentifier, the outputDeviceUID of the volume messages
	desc.str(4, dev.Model)
	desc.flag(7)         // isRemoteControllable
	desc.flag(8)         // isGroupLeader
	desc.str(21, dev.ID) // logicalDeviceID
	desc.float(24, volume)
	desc.flag(25)      // isVolumeControlAvailable
	desc.varint(37, 2) // volumeCapabilities: Absolute

	body.sub(1, desc)

	return frame(nil, TypeUpdateOutputDevice, "", extUpdateOutputDevice, body)
}

func setState(dev Device, info *State, now float64) msg {
	playback, rate := uint64(2), float32(0) // Paused
	if info.Playing {
		playback, rate = 1, 1
	}

	cmds := []Command{Play, Pause, Toggle, Stop}
	if info.CanSkip {
		cmds = append(cmds, Next, Previous)
	}

	if info.CanSeek && info.Duration > 0 {
		cmds = append(cmds, Seek)
	}

	var supported msg

	for _, c := range cmds {
		var info msg

		info.varint(1, uint64(c))
		info.flag(2)
		supported.sub(1, info)
	}

	var meta msg

	meta.str(1, info.Title)
	meta.str(7, info.Subtitle)

	if info.Album != "" {
		meta.str(6, info.Album)
	}

	live := info.Duration <= 0
	if live {
		meta.flag(37) // isAlwaysLive
	} else {
		meta.double(14, info.Duration)
	}

	if info.Station != "" {
		meta.str(52, info.Station) // radioStationName
	}

	meta.flag(26)        // isStreamingContent
	meta.varint(64, 1)   // mediaType: Audio
	meta.float(39, rate) // playbackRate
	meta.double(35, info.Elapsed)
	meta.double(74, now) // elapsedTimeTimestamp

	if len(info.Art) > 0 {
		meta.flag(19) // artworkAvailable
		meta.str(31, info.ArtMIME)
		meta.str(80, itemID(info)) // artworkIdentifier: the item's, as airplay-esp32 gives it
	}

	var item msg

	item.str(1, itemID(info))
	item.sub(2, meta)

	if len(info.Art) > 0 {
		item.bytes(3, info.Art)

		if info.ArtWidth > 0 && info.ArtHeight > 0 {
			item.varint(13, uint64(info.ArtWidth))  // artworkDataWidth
			item.varint(14, uint64(info.ArtHeight)) // artworkDataHeight
		}
	}

	var queue msg

	queue.varint(1, 0) // location
	queue.sub(2, item)

	var body msg

	body.sub(2, supported)
	body.sub(3, queue)
	body.str(4, bundleID) // displayID
	body.str(5, appName)  // displayName
	body.varint(6, playback)
	body.sub(9, playerPath(dev))
	body.double(11, now) // playbackStateTimestamp

	return body
}

// itemID names the queue item after what it is, so a new station, track or cover is a new item:
// the Home tile did not follow next and previous while the identifier stayed the same, and
// dropped the cover when the artwork identifier was not the item's. airplay-esp32 names each
// preset's item apart and gives its artwork the item's identifier.
func itemID(info *State) string {
	sum := fnv.New64a()
	_, _ = fmt.Fprint(sum, info.Title, "\x00", info.Subtitle, "\x00", info.Album, "\x00", info.Station, "\x00",
		info.Duration, "\x00", info.ArtID)

	return "soundtap-" + strconv.FormatUint(sum.Sum64(), 16)
}

// RFC 4122 version and variant bits.
const (
	uuidKeepVersion = 0x0f
	uuidVersion4    = 0x40
	uuidKeepVariant = 0x3f
	uuidVariant     = 0x80
)

// newUUID is a random (version 4) UUID in upper case, as iOS writes them.
func newUUID() string {
	var raw [16]byte

	_, _ = rand.Read(raw[:])
	raw[6] = raw[6]&uuidKeepVersion | uuidVersion4
	raw[8] = raw[8]&uuidKeepVariant | uuidVariant

	return fmt.Sprintf("%X-%X-%X-%X-%X", raw[0:4], raw[4:6], raw[6:8], raw[8:10], raw[10:16])
}

// CommandResult answers a SEND_COMMAND.
//
//nolint:revive // flag-parameter: ok is the result sent
func CommandResult(reqID string, ok bool) []byte {
	var body msg

	if ok {
		body.varint(1, 0) // NoError
		body.varint(2, 0) // Success
	} else {
		body.varint(1, 8) // NoCommandHandlers
		body.varint(2, 2) // CommandFailed
	}

	return frame(nil, TypeSendCommandResult, reqID, extSendCommandResult, body)
}

// VolumeChanged reports the volume, 0..1.
func VolumeChanged(v float32, dev Device) []byte {
	var body msg

	body.float(1, v)
	body.str(3, dev.ID) // outputDeviceUID

	return frame(nil, TypeVolumeDidChange, "", extVolumeDidChange, body)
}

// VolumeResult answers a GET_VOLUME.
func VolumeResult(reqID string, v float32) []byte {
	var body msg

	body.float(1, v)

	return frame(nil, TypeGetVolumeResult, reqID, extGetVolumeResult, body)
}

// Ack acknowledges a request iOS waits on and SoundTap has no specific answer for.
func Ack(reqID string) []byte { return frame(nil, TypeUnknown, reqID, 0, nil) }
