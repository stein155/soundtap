// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package web_test

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/stein155/soundtap/app/internal/web/apierror"
)

// errorCodeSpec is the enum of the Error schema's code property.
type errorCodeSpec struct {
	Enum []apierror.Code `json:"enum"`
}

// settingsRefusalReasons is every reason a refused PUT /api/settings carries, in
// openapi.json's order; TestSettingsRefusalCarriesAReason gets each one from the speaker.
func settingsRefusalReasons() []string {
	return []string{"name_empty", "name_too_long", "name_invalid", "timezone_unknown"}
}

// errorReasonSpec is the enum of the Error schema's reason property.
type errorReasonSpec struct {
	Enum []string `json:"enum"`
}

// errorPropsSpec is the Error schema's properties.
type errorPropsSpec struct {
	Code   errorCodeSpec   `json:"code"`
	Reason errorReasonSpec `json:"reason"`
}

// errorSchemaSpec is the Error schema.
type errorSchemaSpec struct {
	Properties errorPropsSpec `json:"properties"`
}

// errorSchemasSpec is the components' schemas, of which only Error is read.
type errorSchemasSpec struct {
	Error errorSchemaSpec `json:"Error"`
}

// errorComponentsSpec is openapi.json's components section.
type errorComponentsSpec struct {
	Schemas errorSchemasSpec `json:"schemas"`
}

// errorSpec is the part of openapi.json the error-code contract reads.
type errorSpec struct {
	Components errorComponentsSpec `json:"components"`
}

// The UI translates an error by its code, so openapi.json lists exactly the codes the
// speaker writes, in the order apierror.Codes keeps them.
func TestOpenAPIListsEveryErrorCode(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile("openapi.json")
	if err != nil {
		t.Fatal(err)
	}

	var spec errorSpec

	err = json.Unmarshal(raw, &spec)
	if err != nil {
		t.Fatal(err)
	}

	if got := spec.Components.Schemas.Error.Properties.Code.Enum; !slices.Equal(got, apierror.Codes()) {
		t.Errorf("openapi.json Error.code enum %v, apierror.Codes %v", got, apierror.Codes())
	}

	if got := spec.Components.Schemas.Error.Properties.Reason.Enum; !slices.Equal(got, settingsRefusalReasons()) {
		t.Errorf("openapi.json Error.reason enum %v, settingsRefusalReasons %v", got, settingsRefusalReasons())
	}
}
