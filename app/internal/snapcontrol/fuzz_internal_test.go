// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package snapcontrol

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"reflect"
	"testing"

	"github.com/stein155/soundtap/app/internal/multiroom"
)

// FuzzAnswer is one request line from anybody on the home network. The stand-in answers
// with one JSON-RPC 2.0 object, or with nothing for a notification, and echoes the id of a
// request back as it came.
func FuzzAnswer(f *testing.F) {
	for _, seed := range []string{
		`{"id":1,"jsonrpc":"2.0","method":"Server.GetStatus"}`,
		`{"id":"a","jsonrpc":"2.0","method":"Server.GetRPCVersion"}`,
		`{"jsonrpc":"2.0","method":"Client.SetVolume","params":{}}`,
		`{"id":{"x":1},"method":"Server.GetStatus"}`,
		`{"id":null,"method":"Server.GetStatus"}`,
		`{"id":1e400,"method":"Server.GetStatus"}`,
		`[{"id":1}]`,
		`{`,
	} {
		f.Add([]byte(seed))
	}

	rows := func(context.Context) ([]multiroom.Client, error) {
		return []multiroom.Client{{ID: "soundtap-a", Kind: multiroom.KindSoundTap, Name: "A", GroupID: "g"}}, nil
	}
	srv := New(rows, slog.New(slog.DiscardHandler))

	f.Fuzz(func(t *testing.T, line []byte) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 || len(line) > maxLine {
			return // serve passes neither on
		}

		out := srv.answer(line)

		var req struct {
			ID json.RawMessage `json:"id"`
		}

		if out == nil {
			if json.Unmarshal(line, &req) != nil || len(req.ID) != 0 {
				t.Fatalf("no answer to %q", line)
			}

			return
		}

		var got struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      json.RawMessage `json:"id"`
			Result  json.RawMessage `json:"result"`
			Error   *rpcError       `json:"error"`
		}

		err := json.Unmarshal(out, &got)
		if err != nil || got.JSONRPC != "2.0" || (got.Result == nil) == (got.Error == nil) {
			t.Fatalf("answer to %q is no JSON-RPC 2.0 reply: %s", line, out)
		}

		if got.Error == nil && json.Unmarshal(line, &req) == nil && !reflect.DeepEqual(value(req.ID), value(got.ID)) {
			t.Fatalf("id %s came back as %s", req.ID, got.ID)
		}
	})
}

// value is the JSON value raw holds, numbers as written: "\u0026" and "&" are one id.
func value(raw json.RawMessage) any {
	var out any

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	_ = dec.Decode(&out)

	return out
}
