# 0140. One SoundTap release

SoundTap ships one version, recorded in `os/VERSION`, as a GitHub release titled
`SoundTap X.Y.Z` with tag `vX.Y.Z`. Production and preview packages are
`SoundTap-X.Y.Z.stu` and `SoundTap-X.Y.Z-preview.stu`, both signed `kind=core`.
The API promise in ADR 0108 begins with 1.0.0.

0.1.0-alpha.22 is the last `os-v` release and reads both tag forms; it is never withdrawn,
since older speakers read only the first page of 100 releases and reach later ones through it.

This supersedes the two release lanes in ADR 0035 and the release app update path in
ADRs 0048 and 0118. A release updates the whole system and reboots into the other slot;
manual firmware upload remains available with a physical press.
The Home Assistant update entity (ADR 0110) reports and installs the release.
Speakers using only Home Assistant need to install the first combined release from their
Updates page, because their existing software still checks the old app release feed.
`POST /api/update` is removed, and with it the LAN route to an older release in ADR 0113.
