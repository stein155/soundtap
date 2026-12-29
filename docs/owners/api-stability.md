# API stability

SoundTap's HTTP API is what the web page, Music Assistant and your own scripts talk to. This page
says what you can rely on.

**The API reference is at [soundtap.local/docs](http://soundtap.local/docs)**, served by your own
speakers. It lists every route with an example, and lets you try one on the speaker you pick at
the top. In SoundTap itself it is under Settings › Integrations › SoundTap API. The same list
for programs is `http://soundtap.local/api/openapi.json` (OpenAPI 3).

## One address for every speaker

`GET /api/devices` lists all your speakers with their `id`. Every route about one speaker carries
that id, so it does not matter which speaker answers:

```bash
curl http://soundtap.local/api/devices
curl http://soundtap.local/api/devices/{id}/now
```

The same routes also work without the id (`/api/now`), and keep working. At `soundtap.local`
they answer for whichever speaker is behind the name at that moment, which can be another one
after a restart. A script that must reach one particular speaker uses `/api/devices/{id}/…`.

## Finding out what a speaker offers

- `GET /api/version` returns `api`, the API's major version, today `1`. Check it before you depend
  on a route.
- A test in `app/internal/web/openapi_test.go` fails when a registered route is missing from the
  document, so every route is either documented or explicitly internal. The test covers the list
  of routes, not how a speaker behaves.

## Before the first public release

Until then, routes can change without notice. The promise below starts at 1.0.0.

## From the first public release (1.0.0)

- Every route in the document is stable within one `api` version: it keeps its path, method and
  fields, and a client that ignores unknown fields keeps working.
- New routes and new fields can arrive in any release.
- Removing or renaming something raises `api`, and the release notes name the change.
- Internal routes can change at any time. The documented debug bundle's text is diagnostic
  output for people, not a stable machine-readable format.
- Deprecation lasts at least one full minor release and 90 days before removal and an `api`
  increase; a security fix may shorten that window. See [ADR 0108](../decisions/0108-http-api-compatibility-for-1-0.md).

## Outside this promise

Log lines and the update package's layout can change in any release. Files on the speaker can
change format too, but from 1.0.0 on an update carries what they hold over
([ADR 0120](../decisions/0120-on-box-state-migrates.md)).
