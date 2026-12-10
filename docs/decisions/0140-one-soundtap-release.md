# 0140. One SoundTap release

SoundTap ships one version, recorded in `os/VERSION`, as a GitHub release titled
`SoundTap X.Y.Z` with tag `os-vX.Y.Z`. Its production and preview packages retain the
`SoundTap-Core-X.Y.Z.stu` names and `kind=core` signatures so existing speakers and
installers can discover and verify them. The first stable release is 1.0.0; the API promise in ADR 0108 begins there.

0.1.0-alpha.22 is the last `os-v` release and reads both tag forms; it is never withdrawn,
since older speakers read only the first page of 100 releases and reach later ones through it.

Revised 2026-12-10: from the release after 0.1.0-alpha.22 the tag is `vX.Y.Z` and the
packages are `SoundTap-X.Y.Z.stu` and `SoundTap-X.Y.Z-preview.stu`, still signed `kind=core`.

This supersedes the two release lanes in ADR 0035 and the release app update path in
ADRs 0048 and 0118. A release updates the whole system and reboots into the other slot;
the signed upload and developer override remain available with a physical press.
The Home Assistant update entity (ADR 0110) reports and installs the Core release.
Speakers using only Home Assistant need to install the first combined release from their
Updates page, because their existing software still checks the old app release feed.
`POST /api/update` is removed, and with it the LAN route to an older release in ADR 0113.
