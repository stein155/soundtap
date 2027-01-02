// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package spotify

import "regexp"

// imageID matches the i.scdn.co image ids the proxy is allowed to fetch.
var imageID = regexp.MustCompile(`^[0-9a-f]{40}$`)

// ImageURL is where the proxy fetches an image id from.
func ImageURL(id string) (string, bool) {
	if !imageID.MatchString(id) {
		return "", false
	}

	return "https://i.scdn.co/image/" + id, true
}
