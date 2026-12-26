// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"

	"github.com/stein155/soundtap/app/internal/multiroom"
	"github.com/stein155/soundtap/app/internal/outputs"
	"github.com/stein155/soundtap/app/internal/snapcast"
)

// Outputs are this speaker's outputs of another kind: AirPlay speakers of other makers, Cast
// devices and Bluetooth speakers (outputs.Hub, ADRs 0152 to 0154). They are rows of the
// multiroom list, and the calls on a row reach them by its id.
type Outputs interface {
	Rows() []multiroom.Client
	Has(id string) bool
	Active() bool
	Find()
	BluetoothOutputs
	SetMember(id string, member bool) error
	SetVolume(ctx context.Context, id string, percent int, muted bool) error
	SetDelay(id string, delayMS int) error
	Forget(id string) error
	// Close stops the writes of the outputs file, before a factory reset removes it.
	Close() error
}

// BluetoothOutputs is the Bluetooth side of Outputs (ADR 0154).
type BluetoothOutputs interface {
	FindBluetooth() error
	// IsBluetooth reports whether a paired Bluetooth device is an output: it is then no
	// phone of the Bluetooth settings.
	IsBluetooth(addr string) bool
}

// SetOutputs hands the outputs over. Call before serving starts.
func (s *Server) SetOutputs(hub Outputs) { s.outputs = hub }

// SpeakerAt reports whether a SoundTap speaker this one knows of is at addr, or has the
// MAC device id deviceID ("" for none): such a speaker plays along as a speaker, not as an
// output, and an output that turns out to be one is forgotten. A speaker's AirPlay receiver
// is named after that MAC at every address it has. Discovery knows a speaker by it when it
// has no factory serial (the ST300), and the liveness probe learns it from the others'
// /api/info. A speaker that said goodbye, went stale or misses its probes is not counted
// (deviceIP): its address may be another device's by now. This speaker is one too:
// discovery never lists it, so its own addresses are asked of the network interfaces. An
// invalid addr matches by deviceID alone.
func (s *Server) SpeakerAt(addr netip.Addr, deviceID string) bool {
	if addr.IsValid() && ownAddress(net.IP(addr.Unmap().AsSlice())) {
		return true
	}

	now := s.devices.clock()

	s.devices.mu.Lock()
	defer s.devices.mu.Unlock()

	for id, rec := range s.devices.by {
		if rec.device.Departure || rec.misses >= peerMissLimit || now.Sub(rec.seen) > deviceStale {
			continue
		}

		named := strings.EqualFold(id, deviceID) || strings.EqualFold(rec.airplay, deviceID)
		if addr.IsValid() && rec.device.IP == addr.String() || deviceID != "" && named {
			return true
		}
	}

	return false
}

// isOutput reports whether a row id is an output's.
func (s *Server) isOutput(id string) bool { return s.outputs != nil && s.outputs.Has(id) }

// outputsActive reports whether an output is on and answers: the speaker then plays along
// with another device, as it does with a listener.
func (s *Server) outputsActive() bool { return s.outputs != nil && s.outputs.Active() }

// outputVolume is putMultiroomVolume for an output.
func (s *Server) outputVolume(w http.ResponseWriter, r *http.Request, id string, level snapcast.Volume) {
	err := s.outputs.SetVolume(r.Context(), id, level.Percent, level.Muted)
	if err != nil {
		s.failMultiroom(w, r, err)

		return
	}

	writeJSON(w, http.StatusOK, level)
}

// outputMember is putMultiroomMembership for an output.
func (s *Server) outputMember(w http.ResponseWriter, r *http.Request, id string, member bool) {
	err := s.outputs.SetMember(id, member)
	if err != nil {
		s.failMultiroom(w, r, err)

		return
	}

	writeJSON(w, http.StatusOK, map[string]bool{memberKey: member})
}

// putMultiroomDelay sets how much later than the group an output plays.
func (s *Server) putMultiroomDelay(w http.ResponseWriter, r *http.Request) {
	output := r.PathValue("id")

	var body struct {
		DelayMS *int `json:"delayMs"`
	}

	err := decodeJSON(w, r, maxRequestBody, &body)
	if err != nil || body.DelayMS == nil {
		s.badRequest(w, "delayMs required", err)

		return
	}

	if !snapcastIDRE.MatchString(output) || !s.isOutput(output) {
		apiError(w, http.StatusNotFound, multiroom.ErrNoClient.Error())

		return
	}

	err = s.outputs.SetDelay(output, *body.DelayMS)
	if err != nil {
		s.failMultiroom(w, r, err)

		return
	}

	writeJSON(w, http.StatusOK, map[string]int{"delayMs": *body.DelayMS})
}

// forgetOutput is deleteMultiroomClient for an output.
func (s *Server) forgetOutput(w http.ResponseWriter, r *http.Request, id string) {
	err := s.outputs.Forget(id)
	if err != nil {
		s.failMultiroom(w, r, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// postMultiroomFind keeps the home network searched for outputs while a page shows the
// list (outputs.Hub.Find). A speaker without outputs has nothing to search with.
func (s *Server) postMultiroomFind(w http.ResponseWriter, _ *http.Request) {
	if s.outputs != nil {
		s.outputs.Find()
	}

	w.WriteHeader(http.StatusNoContent)
}

// postMultiroomFindBluetooth has this speaker search for Bluetooth speakers and headphones in
// pairing mode for a while (outputs.Hub.FindBluetooth). Switching one on pairs it: no press on
// the speaker, as opening the pairing window takes none (ADR 0154). A model with Bluetooth
// but no adapter found at boot has nothing to search with.
func (s *Server) postMultiroomFindBluetooth(w http.ResponseWriter, r *http.Request) {
	err := outputs.ErrNoBluetooth
	if s.outputs != nil && s.bluetoothPresent() {
		err = s.outputs.FindBluetooth()
	}

	if err != nil {
		s.failMultiroom(w, r, err)

		return
	}

	w.WriteHeader(http.StatusAccepted)
}

// isBluetoothOutput reports whether the paired device at addr is a Bluetooth output.
func (s *Server) isBluetoothOutput(addr string) bool {
	return s.outputs != nil && s.outputs.IsBluetooth(addr)
}

// outputError is the status failMultiroom answers one of the outputs' own errors with.
func outputError(err error) (int, bool) {
	switch {
	case errors.Is(err, outputs.ErrFull), errors.Is(err, outputs.ErrOneBluetooth):
		return http.StatusConflict, true
	case errors.Is(err, outputs.ErrNoBluetooth):
		return http.StatusNotFound, true
	case errors.Is(err, outputs.ErrDelay):
		return http.StatusBadRequest, true
	default:
		return 0, false
	}
}
