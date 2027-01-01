# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# Known CVEs that do not reach SoundTap. Buildroot lists <PKG>_IGNORE_CVES in the
# SBOM's vulnerabilities and `make os-cves` clears them. NVD matches on the version alone, so
# most of these are code we do not build, or kernel fixes NVD has not recorded for 6.12.
#
# One CVE per line, and each line ends in its reason, in a form
# os/support/ignore_cves.py understands and checks (test_ignore_cves.py; `make
# image-check` also checks the CONFIG_ claims against the built kernel.config):
#   fixed in 6.12.N        the kernel CNA's 6.12 fix release, at or below the pinned kernel
#   CONFIG_X off           code behind a symbol our kernel config leaves off or unreachable;
#                          for BUSYBOX read in busybox.config with os/board/rootfs/busybox.fragment,
#                          for HOST_SOUNDTAP_BOOTLOADERS in both the SPL and U-Boot configs
#   BR2_PACKAGE_X off      a Buildroot option the defconfig leaves off and no package of ours selects;
#                          `make image-check` also checks it off in the built Buildroot .config
#   CONFIG_X=m             code built only as a module the image does not carry
#   bug came in X.Y        introduced after 6.12
#   not in 6.12            the 6.12 code differs: the bug's code path does not exist there
#   fixed by our patch     a patch of ours for the package names the CVE
#   fixed in/before V      the package version we ship already has the fix
#   mitigated by sysctl K=V  the init script's set_kernel_params writes the /proc/sys key K with V
#                          (checked against os/overlay/etc/init.d/soundtap)
#   not built for Linux    a package's file only another platform builds (the kernel names
#                          its CONFIG_ symbol instead)
#   ffmpeg filter X not built  a filter, muxer, demuxer, protocol, encoder or decoder
#                          soundtap-ffmpeg.mk leaves out (also 'ffmpeg muxer X', 'ffmpeg
#                          demuxer X', 'ffmpeg protocol X', 'ffmpeg encoder X', 'ffmpeg decoder X')
#   ffmpeg library X not built  a library soundtap-ffmpeg.mk passes --disable-X for
#   not reachable          built, but nothing on the speaker reaches the code; the line says why
#   another product        a record NVD found by the package's name that is about something else
#   not a kernel flaw      an old record whose CPE names the kernel, but whose text is a program
#                          the image does not carry
#   maintainer accepted    open, with the maintainer's recorded acceptance and why

# Linux 6.12.124 (BR2_LINUX_KERNEL_CUSTOM_VERSION_VALUE in os/configs/soundtap_defconfig).
#
# Fixed in a 6.12 stable release at or below 6.12.124. The fix release is from the kernel CNA
# (git.kernel.org vulns.git, cve/published/<year>/<id>.json); NVD has not recorded the 6.12
# backport, so it still matches the version.
LINUX_IGNORE_CVES += CVE-2024-52560 # fixed in 6.12.110
LINUX_IGNORE_CVES += CVE-2024-57995 # fixed in 6.12.57
LINUX_IGNORE_CVES += CVE-2024-58074 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2024-58093 # fixed in 6.12.23
LINUX_IGNORE_CVES += CVE-2024-58094 # fixed in 6.12.108
LINUX_IGNORE_CVES += CVE-2024-58095 # fixed in 6.12.108
LINUX_IGNORE_CVES += CVE-2024-58096 # fixed in 6.12.69
LINUX_IGNORE_CVES += CVE-2024-58097 # fixed in 6.12.68
LINUX_IGNORE_CVES += CVE-2025-21709 # fixed in 6.12.83
LINUX_IGNORE_CVES += CVE-2025-21751 # fixed in 6.12.48
LINUX_IGNORE_CVES += CVE-2025-21807 # fixed in 6.12.96
LINUX_IGNORE_CVES += CVE-2025-21833 # fixed in 6.12.57
LINUX_IGNORE_CVES += CVE-2025-22104 # fixed in 6.12.108
LINUX_IGNORE_CVES += CVE-2025-22107 # fixed in 6.12.59
LINUX_IGNORE_CVES += CVE-2025-22108 # fixed in 6.12.109
LINUX_IGNORE_CVES += CVE-2025-22109 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-22111 # fixed in 6.12.65
LINUX_IGNORE_CVES += CVE-2025-22116 # fixed in 6.12.80
LINUX_IGNORE_CVES += CVE-2025-22117 # fixed in 6.12.80
LINUX_IGNORE_CVES += CVE-2025-22121 # fixed in 6.12.59
LINUX_IGNORE_CVES += CVE-2025-22127 # fixed in 6.12.109
LINUX_IGNORE_CVES += CVE-2025-23129 # fixed in 6.12.59
LINUX_IGNORE_CVES += CVE-2025-23131 # fixed in 6.12.95
LINUX_IGNORE_CVES += CVE-2025-23132 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-23135 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-23137 # fixed in 6.12.35
LINUX_IGNORE_CVES += CVE-2025-37743 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-37746 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-37803 # fixed in 6.12.57
LINUX_IGNORE_CVES += CVE-2025-37860 # fixed in 6.12.57
LINUX_IGNORE_CVES += CVE-2025-37906 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-38029 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-38041 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-38042 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-38064 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-38132 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-38137 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-38140 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-38187 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-38199 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-38203 # fixed in 6.12.108
LINUX_IGNORE_CVES += CVE-2025-38204 # fixed in 6.12.113
LINUX_IGNORE_CVES += CVE-2025-38205 # fixed in 6.12.109
LINUX_IGNORE_CVES += CVE-2025-38206 # fixed in 6.12.108
LINUX_IGNORE_CVES += CVE-2025-38207 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-38234 # fixed in 6.12.64
LINUX_IGNORE_CVES += CVE-2025-38237 # fixed in 6.12.108
LINUX_IGNORE_CVES += CVE-2025-38248 # fixed in 6.12.67
LINUX_IGNORE_CVES += CVE-2025-38261 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-38284 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-38359 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-38421 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-38426 # fixed in 6.12.78
LINUX_IGNORE_CVES += CVE-2025-38584 # fixed in 6.12.86
LINUX_IGNORE_CVES += CVE-2025-38591 # fixed in 6.12.67
LINUX_IGNORE_CVES += CVE-2025-38597 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-38605 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-38621 # fixed in 6.12.109
LINUX_IGNORE_CVES += CVE-2025-38627 # fixed in 6.12.78
LINUX_IGNORE_CVES += CVE-2025-38636 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-38656 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-39677 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-39764 # fixed in 6.12.78
LINUX_IGNORE_CVES += CVE-2025-39775 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-39789 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-39830 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-39833 # fixed in 6.12.108
LINUX_IGNORE_CVES += CVE-2025-39834 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-39859 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-39862 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-39910 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-39925 # fixed in 6.12.108
LINUX_IGNORE_CVES += CVE-2025-39933 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-39958 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-40005 # fixed in 6.12.78
LINUX_IGNORE_CVES += CVE-2025-40325 # fixed in 6.12.64
LINUX_IGNORE_CVES += CVE-2025-68351 # fixed in 6.12.68
LINUX_IGNORE_CVES += CVE-2025-71074 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-71117 # fixed in 6.12.121
LINUX_IGNORE_CVES += CVE-2025-71141 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-71152 # fixed in 6.12.78
LINUX_IGNORE_CVES += CVE-2025-71161 # fixed in 6.12.78
LINUX_IGNORE_CVES += CVE-2025-71221 # fixed in 6.12.78
LINUX_IGNORE_CVES += CVE-2025-71227 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-71285 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2025-71289 # fixed in 6.12.92
LINUX_IGNORE_CVES += CVE-2025-71313 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-22981 # fixed in 6.12.80
LINUX_IGNORE_CVES += CVE-2026-22985 # fixed in 6.12.80
LINUX_IGNORE_CVES += CVE-2026-22986 # fixed in 6.12.83
LINUX_IGNORE_CVES += CVE-2026-22993 # fixed in 6.12.80
LINUX_IGNORE_CVES += CVE-2026-23007 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-23017 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-23066 # fixed in 6.12.78
LINUX_IGNORE_CVES += CVE-2026-23070 # fixed in 6.12.78
LINUX_IGNORE_CVES += CVE-2026-23104 # fixed in 6.12.78
LINUX_IGNORE_CVES += CVE-2026-23137 # fixed in 6.12.110
LINUX_IGNORE_CVES += CVE-2026-23138 # fixed in 6.12.78
LINUX_IGNORE_CVES += CVE-2026-23157 # fixed in 6.12.78
LINUX_IGNORE_CVES += CVE-2026-23171 # fixed in 6.12.90
LINUX_IGNORE_CVES += CVE-2026-23208 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-23210 # fixed in 6.12.80
LINUX_IGNORE_CVES += CVE-2026-23217 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-23226 # fixed in 6.12.77
LINUX_IGNORE_CVES += CVE-2026-23247 # fixed in 6.12.94
LINUX_IGNORE_CVES += CVE-2026-23259 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-23272 # fixed in 6.12.91
LINUX_IGNORE_CVES += CVE-2026-23327 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-23346 # fixed in 6.12.93
LINUX_IGNORE_CVES += CVE-2026-23371 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-23377 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-23385 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-23394 # fixed in 6.12.92
LINUX_IGNORE_CVES += CVE-2026-23444 # fixed in 6.12.84
LINUX_IGNORE_CVES += CVE-2026-23469 # fixed in 6.12.92
LINUX_IGNORE_CVES += CVE-2026-23472 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-31420 # fixed in 6.12.92
LINUX_IGNORE_CVES += CVE-2026-31456 # fixed in 6.12.84
LINUX_IGNORE_CVES += CVE-2026-31486 # fixed in 6.12.92
LINUX_IGNORE_CVES += CVE-2026-31493 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-31499 # fixed in 6.12.88
LINUX_IGNORE_CVES += CVE-2026-31526 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-31560 # fixed in 6.12.92
LINUX_IGNORE_CVES += CVE-2026-31562 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-31579 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-31592 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-31613 # fixed in 6.12.91
LINUX_IGNORE_CVES += CVE-2026-31630 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-31663 # fixed in 6.12.94
LINUX_IGNORE_CVES += CVE-2026-31709 # fixed in 6.12.86
LINUX_IGNORE_CVES += CVE-2026-31715 # fixed in 6.12.86
LINUX_IGNORE_CVES += CVE-2026-31717 # fixed in 6.12.92
LINUX_IGNORE_CVES += CVE-2026-31732 # fixed in 6.12.95
LINUX_IGNORE_CVES += CVE-2026-31771 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43009 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43010 # fixed in 6.12.95
LINUX_IGNORE_CVES += CVE-2026-43022 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43034 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43042 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43048 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43053 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43083 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43101 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43109 # fixed in 6.12.88
LINUX_IGNORE_CVES += CVE-2026-43116 # fixed in 6.12.94
LINUX_IGNORE_CVES += CVE-2026-43118 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43127 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43172 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43185 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43191 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43197 # fixed in 6.12.103
LINUX_IGNORE_CVES += CVE-2026-43198 # fixed in 6.12.110
LINUX_IGNORE_CVES += CVE-2026-43204 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43213 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43216 # fixed in 6.12.95
LINUX_IGNORE_CVES += CVE-2026-43219 # fixed in 6.12.93
LINUX_IGNORE_CVES += CVE-2026-43234 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43245 # fixed in 6.12.91
LINUX_IGNORE_CVES += CVE-2026-43263 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43272 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43294 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43298 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43299 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43303 # fixed in 6.12.93
LINUX_IGNORE_CVES += CVE-2026-43308 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43309 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43310 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43311 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43325 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43331 # fixed in 6.12.93
LINUX_IGNORE_CVES += CVE-2026-43337 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43344 # fixed in 6.12.109
LINUX_IGNORE_CVES += CVE-2026-43346 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43352 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43353 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43355 # fixed in 6.12.95
LINUX_IGNORE_CVES += CVE-2026-43414 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43443 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43463 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43464 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43465 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43485 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-43500 # fixed in 6.12.88
LINUX_IGNORE_CVES += CVE-2026-45897 # fixed in 6.12.101
LINUX_IGNORE_CVES += CVE-2026-45901 # fixed in 6.12.101
LINUX_IGNORE_CVES += CVE-2026-45932 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-45934 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-45940 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-45944 # fixed in 6.12.97
LINUX_IGNORE_CVES += CVE-2026-45956 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-45961 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-45963 # fixed in 6.12.108
LINUX_IGNORE_CVES += CVE-2026-46014 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-46032 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-46044 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-46054 # fixed in 6.12.95
LINUX_IGNORE_CVES += CVE-2026-46059 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-46066 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-46071 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-46092 # fixed in 6.12.86
LINUX_IGNORE_CVES += CVE-2026-46093 # fixed in 6.12.96
LINUX_IGNORE_CVES += CVE-2026-46130 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-46148 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-46171 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-46175 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-46181 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-46203 # fixed in 6.12.94
LINUX_IGNORE_CVES += CVE-2026-46228 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-46242 # fixed in 6.12.95
LINUX_IGNORE_CVES += CVE-2026-46245 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-46252 # fixed in 6.12.95
LINUX_IGNORE_CVES += CVE-2026-46256 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-46272 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-46302 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-46324 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-46325 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-46330 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-52937 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-52944 # fixed in 6.12.110
LINUX_IGNORE_CVES += CVE-2026-52956 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-52983 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-52988 # fixed in 6.12.112
LINUX_IGNORE_CVES += CVE-2026-52991 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-53000 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-53005 # fixed in 6.12.97
LINUX_IGNORE_CVES += CVE-2026-53009 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-53010 # fixed in 6.12.110
LINUX_IGNORE_CVES += CVE-2026-53017 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-53018 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-53024 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-53025 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-53027 # fixed in 6.12.96
LINUX_IGNORE_CVES += CVE-2026-53078 # fixed in 6.12.101
LINUX_IGNORE_CVES += CVE-2026-53089 # fixed in 6.12.108
LINUX_IGNORE_CVES += CVE-2026-53090 # fixed in 6.12.101
LINUX_IGNORE_CVES += CVE-2026-53091 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-53092 # fixed in 6.12.105
LINUX_IGNORE_CVES += CVE-2026-53102 # fixed in 6.12.109
LINUX_IGNORE_CVES += CVE-2026-53103 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-53104 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-53108 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-53109 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-53113 # fixed in 6.12.109
LINUX_IGNORE_CVES += CVE-2026-53118 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-53167 # fixed in 6.12.95
LINUX_IGNORE_CVES += CVE-2026-53178 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-53179 # fixed in 6.12.95
LINUX_IGNORE_CVES += CVE-2026-53224 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-53226 # fixed in 6.12.96
LINUX_IGNORE_CVES += CVE-2026-53232 # fixed in 6.12.94
LINUX_IGNORE_CVES += CVE-2026-53250 # fixed in 6.12.110
LINUX_IGNORE_CVES += CVE-2026-53258 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-53260 # fixed in 6.12.97
LINUX_IGNORE_CVES += CVE-2026-53277 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-53281 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-53284 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-53285 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-53292 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-53297 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-53313 # fixed in 6.12.109
LINUX_IGNORE_CVES += CVE-2026-53321 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-53330 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-53365 # fixed in 6.12.97
LINUX_IGNORE_CVES += CVE-2026-53368 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-53377 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-53401 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-63998 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-63999 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-64006 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-64036 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-64038 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-64058 # fixed in 6.12.110
LINUX_IGNORE_CVES += CVE-2026-64060 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-64068 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-64076 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-64077 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-64079 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-64082 # fixed in 6.12.108
LINUX_IGNORE_CVES += CVE-2026-64117 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-64146 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-64154 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-64159 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-64190 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-64210 # fixed in 6.12.110
LINUX_IGNORE_CVES += CVE-2026-64213 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-64216 # fixed in 6.12.106
LINUX_IGNORE_CVES += CVE-2026-64283 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-64388 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-64389 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-64400 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-98049 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-98053 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-98062 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-98131 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-98134 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-98156 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-98161 # fixed in 6.12.112
LINUX_IGNORE_CVES += CVE-2026-100072 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-100074 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-100076 # fixed in 6.12.114
LINUX_IGNORE_CVES += CVE-2026-100077 # fixed in 6.12.114

# Code our kernel does not build: omap2plus_defconfig plus os/board/image/linux.fragment
# leaves the symbol off, or its dependencies make it unreachable. Checked against the CNA's
# program files and a kernel config generated from that defconfig and fragment.
LINUX_IGNORE_CVES += CVE-2020-25672 # NFC LLCP, fixed in 5.12: CONFIG_NFC off
LINUX_IGNORE_CVES += CVE-2020-27815 # JFS, fixed in 5.10.4: CONFIG_JFS_FS off
LINUX_IGNORE_CVES += CVE-2021-20194 # BPF getsockopt hook, fixed in 5.11: CONFIG_CGROUPS off, CONFIG_BPF_SYSCALL off
LINUX_IGNORE_CVES += CVE-2024-58015 # drivers/net/wireless/ath/ath12k: CONFIG_ATH12K off
LINUX_IGNORE_CVES += CVE-2025-21752 # fs/btrfs: CONFIG_BTRFS_FS off
LINUX_IGNORE_CVES += CVE-2025-37880 # arch/um: CONFIG_UML off
LINUX_IGNORE_CVES += CVE-2025-38036 # drivers/gpu/drm/xe: CONFIG_DRM off, CONFIG_DRM_XE off
LINUX_IGNORE_CVES += CVE-2025-38311 # drivers/net/ethernet/intel/iavf: CONFIG_IAVF off
LINUX_IGNORE_CVES += CVE-2025-39762 # drivers/gpu/drm/amd/display: CONFIG_DRM off, CONFIG_DRM_AMDGPU off
LINUX_IGNORE_CVES += CVE-2025-71202 # drivers/iommu/iommu-sva.c: CONFIG_IOMMU_SVA off
LINUX_IGNORE_CVES += CVE-2025-71302 # drivers/gpu/drm/panthor: CONFIG_DRM off, CONFIG_DRM_PANTHOR off
LINUX_IGNORE_CVES += CVE-2025-71315 # drivers/gpu/drm/vkms: CONFIG_DRM off, CONFIG_DRM_VKMS off
LINUX_IGNORE_CVES += CVE-2026-23207 # drivers/spi/spi-tegra210-quad.c: CONFIG_SPI_TEGRA210_QUAD off
LINUX_IGNORE_CVES += CVE-2026-23265 # fs/f2fs: CONFIG_F2FS_FS off
LINUX_IGNORE_CVES += CVE-2026-23348 # drivers/cxl: CONFIG_CXL_BUS off
LINUX_IGNORE_CVES += CVE-2026-31435 # fs/netfs: CONFIG_NETFS_SUPPORT off
LINUX_IGNORE_CVES += CVE-2026-31536 # fs/smb/server: CONFIG_SMB_SERVER off
LINUX_IGNORE_CVES += CVE-2026-31537 # fs/smb/server: CONFIG_SMB_SERVER off
LINUX_IGNORE_CVES += CVE-2026-31591 # arch/x86/kvm: CONFIG_X86 off, CONFIG_KVM off
LINUX_IGNORE_CVES += CVE-2026-31692 # rtnetlink peer netns of paired devices (veth, vxcan, netkit): CONFIG_NAMESPACES off, CONFIG_VETH off, CONFIG_CAN off
LINUX_IGNORE_CVES += CVE-2026-31777 # sound/pci/ctxfi: CONFIG_SND_CTXFI off
LINUX_IGNORE_CVES += CVE-2026-43220 # drivers/iommu/amd: CONFIG_AMD_IOMMU off
LINUX_IGNORE_CVES += CVE-2026-43301 # drivers/media/platform/chips-media/wave5: CONFIG_VIDEO_WAVE_VPU off
LINUX_IGNORE_CVES += CVE-2026-43326 # kernel/sched/ext.c: CONFIG_SCHED_CLASS_EXT off
LINUX_IGNORE_CVES += CVE-2026-46017 # mm/huge_memory.c deferred split queue: CONFIG_TRANSPARENT_HUGEPAGE off
LINUX_IGNORE_CVES += CVE-2026-46153 # net/8021q: CONFIG_VLAN_8021Q off
LINUX_IGNORE_CVES += CVE-2026-46279 # memory allocation profiling: CONFIG_MEM_ALLOC_PROFILING off
LINUX_IGNORE_CVES += CVE-2026-46314 # drivers/gpu/drm/v3d: CONFIG_DRM off, CONFIG_DRM_V3D off
LINUX_IGNORE_CVES += CVE-2026-52953 # drivers/iommu/intel: CONFIG_INTEL_IOMMU off
LINUX_IGNORE_CVES += CVE-2026-52994 # net/vmw_vsock: CONFIG_VSOCKETS off
LINUX_IGNORE_CVES += CVE-2026-53106 # kernel/bpf/bpf_local_storage.c: CONFIG_BPF_SYSCALL off
LINUX_IGNORE_CVES += CVE-2026-53246 # net/sctp: CONFIG_IP_SCTP off
LINUX_IGNORE_CVES += CVE-2026-63805 # drivers/crypto/nx: CONFIG_CRYPTO_DEV_NX off
LINUX_IGNORE_CVES += CVE-2026-63819 # fs/f2fs: CONFIG_F2FS_FS off
LINUX_IGNORE_CVES += CVE-2026-64066 # fs/netfs: CONFIG_NETFS_SUPPORT off
LINUX_IGNORE_CVES += CVE-2026-64067 # fs/netfs: CONFIG_NETFS_SUPPORT off
LINUX_IGNORE_CVES += CVE-2026-64160 # fs/9p, fs/afs: CONFIG_9P_FS off, CONFIG_AFS_FS off
LINUX_IGNORE_CVES += CVE-2026-64212 # drivers/net/wireless/intel/iwlwifi/mld: CONFIG_IWLWIFI off
LINUX_IGNORE_CVES += CVE-2026-64255 # drivers/net/wireless/intel/iwlwifi/mld: CONFIG_IWLWIFI off
LINUX_IGNORE_CVES += CVE-2026-64520 # drivers/firmware/arm_ffa: CONFIG_ARM_FFA_TRANSPORT off, CONFIG_ARM64 off
LINUX_IGNORE_CVES += CVE-2026-68086 # mm/khugepaged.c: CONFIG_TRANSPARENT_HUGEPAGE off
LINUX_IGNORE_CVES += CVE-2026-98087 # sched/rt, sched/dl push code: CONFIG_SMP off
LINUX_IGNORE_CVES += CVE-2026-98115 # fs/smb/server: CONFIG_SMB_SERVER off
LINUX_IGNORE_CVES += CVE-2026-98118 # fs/netfs: CONFIG_NETFS_SUPPORT off
LINUX_IGNORE_CVES += CVE-2026-98119 # fs/netfs: CONFIG_NETFS_SUPPORT off
LINUX_IGNORE_CVES += CVE-2026-98125 # fs/smb/client: CONFIG_CIFS off
LINUX_IGNORE_CVES += CVE-2026-98162 # fs/smb/server: CONFIG_SMB_SERVER off

# Another architecture: the kernel is built for ARCH=arm (BR2_arm), never these.
LINUX_IGNORE_CVES += CVE-2025-21949 # arch/loongarch/mm: CONFIG_LOONGARCH off
LINUX_IGNORE_CVES += CVE-2026-23102 # arch/arm64/kernel: CONFIG_ARM64 off
LINUX_IGNORE_CVES += CVE-2026-31568 # arch/s390/mm: CONFIG_S390 off
LINUX_IGNORE_CVES += CVE-2026-43416 # arch/powerpc/perf: CONFIG_PPC off
LINUX_IGNORE_CVES += CVE-2026-46147 # arch/arm64/kvm: CONFIG_ARM64 off
LINUX_IGNORE_CVES += CVE-2026-46317 # arch/arm64/kvm: CONFIG_ARM64 off
LINUX_IGNORE_CVES += CVE-2026-63941 # arch/arm64/kvm: CONFIG_ARM64 off

# Built only as modules, and os/board/rootfs/post-build.sh deletes every module but the
# ST300's CPSW switch, its MDIO bus and its GMII selector.
LINUX_IGNORE_CVES += CVE-2026-64078 # x_tables, ip_tables, iptable_nat: CONFIG_NETFILTER_XTABLES=m, CONFIG_IP_NF_IPTABLES=m

# Introduced after 6.12 (the CNA's first affected release), so 6.12 never had the bug.
LINUX_IGNORE_CVES += CVE-2025-39745 # kernel/rcu/rcutorture.c: bug came in 6.14, and CONFIG_RCU_TORTURE_TEST off
LINUX_IGNORE_CVES += CVE-2025-39822 # io_uring/kbuf.c: bug came in 6.15
LINUX_IGNORE_CVES += CVE-2025-39905 # phylink lock: bug came in 6.14
LINUX_IGNORE_CVES += CVE-2026-31608 # ksmbd SMB Direct: bug came in 7.0, and CONFIG_SMB_SERVER off
LINUX_IGNORE_CVES += CVE-2026-31609 # SMB client SMB Direct: bug came in 7.0, and CONFIG_CIFS off
LINUX_IGNORE_CVES += CVE-2026-43131 # amdgpu SMU: bug came in 6.19, and CONFIG_DRM_AMDGPU off
LINUX_IGNORE_CVES += CVE-2026-46096 # drivers/char/tpm: bug came in 6.19, and CONFIG_TCG_TPM off
LINUX_IGNORE_CVES += CVE-2026-53107 # libertas USB: bug came in 7.0, and CONFIG_LIBERTAS=m

# Open in 6.12 stable, built here, fixed upstream in 6.18 and later: our patch carries the fix
# (os/board/rootfs/linux-patches). CVE-2026-23152 is listed as affecting 6.7 and later, but 6.12's
# code never had the bug.
LINUX_IGNORE_CVES += CVE-2026-23152 # net/mac80211/mlme.c: not in 6.12, whose ieee80211_parse_adv_t2l() and ieee80211_parse_neg_ttlm() return before the link map read when the default link map is set
LINUX_IGNORE_CVES += CVE-2026-43115 # kernel/rcu/srcutiny.c, CONFIG_TINY_SRCU=y: fixed by our patch

# Old records whose CPE names every kernel version. Each is fixed in a mainline release before 6.12,
# or is not the kernel's code at all, or does not apply to what the image runs.
LINUX_IGNORE_CVES += CVE-2019-3016 # KVM guest PV TLB, arch/x86: CONFIG_X86 off
LINUX_IGNORE_CVES += CVE-2019-3819 # drivers/hid/hid-debug.c, built only with debugfs: CONFIG_DEBUG_FS off, and fixed in 4.19.20
LINUX_IGNORE_CVES += CVE-2019-3887 # KVM nested x2APIC, arch/x86/kvm: CONFIG_X86 off, CONFIG_KVM off
LINUX_IGNORE_CVES += CVE-2021-3564 # HCI UART double free, hci_ldisc: fixed in 5.10.46 and 5.13
LINUX_IGNORE_CVES += CVE-2021-3669 # SysV shm accounting: fixed in 5.15
LINUX_IGNORE_CVES += CVE-2022-4543 # EntryBleed, x86 page table isolation: CONFIG_X86 off
LINUX_IGNORE_CVES += CVE-2022-38096 # drivers/gpu/drm/vmwgfx: CONFIG_DRM off, CONFIG_DRM_VMWGFX off
LINUX_IGNORE_CVES += CVE-1999-0656 # rpc.ugidd is a userland NFS daemon: not a kernel flaw
LINUX_IGNORE_CVES += CVE-2007-4998 # GNU cp preserving symlinks, coreutils: not a kernel flaw
LINUX_IGNORE_CVES += CVE-2025-4598 # systemd-coredump, and the image has no systemd: not a kernel flaw

# Mitigated by the image.
LINUX_IGNORE_CVES += CVE-2010-4563 # ICMPv6 echo to a multicast address reveals a promiscuous interface, unfixed upstream: mitigated by sysctl net/ipv6/icmp/echo_ignore_multicast=1 and net/ipv6/icmp/echo_ignore_anycast=1

# Open in 6.12, with the maintainer's acceptance.
LINUX_IGNORE_CVES += CVE-2026-63858 # nf_tables, no 6.12 fix yet; needs CAP_NET_ADMIN, and there are no user namespaces (CONFIG_NAMESPACES off): maintainer accepted
LINUX_IGNORE_CVES += CVE-2026-62840 # local privilege escalation, Microsoft's record names no component or fix; production has no shell, login or SSH, so it needs code running on the speaker first: maintainer accepted

# libplist 2.4.0: 2017 records with no version range; all three were fixed before libplist 2.0.0
# (April 2017; upstream issues #86, #88 and #89, the last in a4563ff and 4765d9a).
LIBPLIST_IGNORE_CVES += CVE-2017-5835 # fixed before 2.0.0 (upstream #86, #88)
LIBPLIST_IGNORE_CVES += CVE-2017-5836 # fixed before 2.0.0 (upstream #86, #88)
LIBPLIST_IGNORE_CVES += CVE-2017-5834 # fixed before 2.0.0 (upstream #89)

# Avahi 0.8: the simple protocol socket accepted unlimited clients. Upstream's fix (pull request
# 975) is not merged; os/board/common/patches/avahi carries its global limit.
AVAHI_IGNORE_CVES += CVE-2025-59529 # fixed by our patch

# D-Bus 1.14.10: libdbus took a signal carrying a REPLY_SERIAL for the reply to a method call,
# and dbus-daemon let such a signal use up the real reply. Upstream fixed both in 1.16.6, which
# builds only with Meson while Buildroot's recipe is for 1.14; os/board/common/patches/dbus
# carries upstream's three commits instead.
DBUS_IGNORE_CVES += CVE-2026-143951 # fixed by our patch
DBUS_IGNORE_CVES += CVE-2026-143952 # fixed by our patch

# musl 1.2.6, the C library of the toolchain. Buildroot's patch for CVE-2026-107891 missed one
# overflow in regcomp; os/board/toolchain/patches/musl carries upstream's fix for that.
MUSL_IGNORE_CVES += CVE-2026-162324 # fixed by our patch

# GLib 2.82.5, the Buildroot LTS's, which patches and ignores CVE-2025-6052, CVE-2025-7039,
# CVE-2025-14087 and CVE-2026-58016 itself. Upstream fixed the ones below in 2.86.3
# (CVE-2025-13601, CVE-2025-14512) and 2.88.1 or later (the 2026 ones); the LTS's recipe and
# patches are for 2.82, so os/board/common/patches/libglib2 carries each upstream fix instead
# of a newer GLib.
LIBGLIB2_IGNORE_CVES += CVE-2025-13601 # fixed by our patch
LIBGLIB2_IGNORE_CVES += CVE-2026-58014 # fixed by our patch
LIBGLIB2_IGNORE_CVES += CVE-2025-14512 # fixed by our patch
LIBGLIB2_IGNORE_CVES += CVE-2026-58010 # fixed by our patch
LIBGLIB2_IGNORE_CVES += CVE-2026-58011 # fixed by our patch
LIBGLIB2_IGNORE_CVES += CVE-2026-58012 # fixed by our patch
LIBGLIB2_IGNORE_CVES += CVE-2026-58013 # fixed by our patch
LIBGLIB2_IGNORE_CVES += CVE-2026-58015 # fixed by our patch
# Integer overflow in protect_argv_string(), GLib's Windows spawn code (upstream #3668).
LIBGLIB2_IGNORE_CVES += CVE-2025-4056 # glib/gspawn-win32.c, Windows only (glib/meson.build): not built for Linux

# ffmpeg 9.1 (os/package/soundtap-ffmpeg), the newest release; it fixes the 2026-11-24 batch
# of CVEs that 9.0.3 had. NVD ends CVE-2025-25468's range, like CVE-2025-25469's, at the date
# "2025-01-13", not a version; the fix (d5873be, January 2025) is in 9.0.2.
# The CVEs below are open upstream (NVD: "through 9.1"), all in libavfilter filters our ffmpeg
# leaves out (SOUNDTAP_FFMPEG_FILTERS: aresample volume bass aformat afade, built
# --disable-everything). textutils.c is linked only by drawtext, drawvg and the qrencode filters.
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2025-25469 # fixed in 9.0.2
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2025-25468 # fixed in 9.0.2
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151018 # ffmpeg filter tremolo not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151019 # ffmpeg filters drawgraph, adrawgraph not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151020 # ffmpeg filter v360 not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151021 # ffmpeg filter v360 not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151022 # ffmpeg filter ladspa not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151023 # ffmpeg filter flanger not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151024 # ffmpeg filter vibrato not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151025 # ffmpeg filter stereo3d not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151026 # ffmpeg filter mcompand not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151027 # ffmpeg filter drawvg not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151028 # ffmpeg filter vaguedenoiser not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151029 # ffmpeg filter showfreqs not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151030 # ffmpeg filter headphone not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151031 # ffmpeg filters drawtext, drawvg, qrencode, qrencodesrc not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151032 # ffmpeg filter aecho not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151033 # ffmpeg filter hflip not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151034 # ffmpeg filter showvolume not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151035 # ffmpeg filter removelogo not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151036 # ffmpeg filter waveform not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151037 # ffmpeg filter smartblur not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151038 # ffmpeg filter removegrain not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151039 # ffmpeg filter swapuv not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151040 # ffmpeg filter headphone not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151041 # ffmpeg filter dctdnoiz not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151042 # ffmpeg filter dctdnoiz not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151043 # ffmpeg filter vibrato not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151044 # ffmpeg filters histogram, thistogram not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151045 # ffmpeg filters movie, amovie not built

# CVEs NVD has not analysed yet, found by the package's name (tools/release/os_cves.py), for
# the packages below. Versions are from the CNA records or the upstream fixes.

# BlueZ 5.79. bluetoothd is a sink and an AVRCP controller and target for the phone; nothing on
# the speaker registers a local media player (org.bluez.Media1.RegisterPlayer), and EATT is off
# (main.conf leaves [GATT] Channels at 1).
BLUEZ5_UTILS_IGNORE_CVES += CVE-2026-19774 # fixed by our patch
BLUEZ5_UTILS_IGNORE_CVES += CVE-2026-80186 # fixed by our patch
BLUEZ5_UTILS_IGNORE_CVES += CVE-2026-156494 # AVRCP browsing lists only local players, and the speaker registers none; no upstream fix: not reachable
BLUEZ5_UTILS_IGNORE_CVES += CVE-2026-159594 # ATT signed write of 64 KiB that only a local D-Bus GATT client asks for; soundtapd asks for none: not reachable

# OpenSSL 3.5.10. Its TLS users: soundtapd does not link it (Go); snapserver, shairport-sync,
# ffmpeg's https, librespot and wpa_supplicant/hostapd do. None calls EVP CCM, X9.31 or GOST.
LIBOPENSSL_IGNORE_CVES += CVE-2026-107493 # fixed in 3.5.10
LIBOPENSSL_IGNORE_CVES += CVE-2026-107494 # fixed in 3.5.10
LIBOPENSSL_IGNORE_CVES += CVE-2026-107496 # fixed in 3.5.10
LIBOPENSSL_IGNORE_CVES += CVE-2026-121482 # fixed in 3.5.10
LIBOPENSSL_IGNORE_CVES += CVE-2026-124709 # fixed in 3.5.10
LIBOPENSSL_IGNORE_CVES += CVE-2026-84786 # fixed in 3.5.10
LIBOPENSSL_IGNORE_CVES += CVE-2026-88823 # fixed in 3.5.10
LIBOPENSSL_IGNORE_CVES += CVE-2026-95691 # fixed in 3.5.10
LIBOPENSSL_IGNORE_CVES += CVE-2026-120665 # ECH; bug came in 4.0 (OpenSSL's advisory of 2026-12-01: 3.5 not affected)
LIBOPENSSL_IGNORE_CVES += CVE-2026-120667 # bug came in 4.0 (OpenSSL's advisory of 2026-12-01: 3.5 not affected)
LIBOPENSSL_IGNORE_CVES += CVE-2026-123780 # bug came in 4.0 (OpenSSL's advisory of 2026-12-01: 3.5 not affected)
LIBOPENSSL_IGNORE_CVES += CVE-2026-72896 # EVP CCM with the key set before the IV length; OpenSSL's TLS does not, and nothing else here calls CCM: not reachable

# expat 2.11.0. Linked by dbus-daemon (its own configuration, root's, on the read-only rootfs),
# avahi-daemon (/etc/avahi/services: our own files, empty in production) and snapserver
# (airplay:// stream metadata only; SoundTap configures one pipe:// source and its control on
# 127.0.0.1). soundtapd parses XML
# with Go's encoding/xml. None of them parses XML from the network, a Bluetooth peer or a
# file a person supplies; none uses parameter or external entities or suspends the parser.
EXPAT_IGNORE_CVES += CVE-2026-102633 # fixed in 2.9.0
EXPAT_IGNORE_CVES += CVE-2026-77214 # fixed in 2.9.0
EXPAT_IGNORE_CVES += CVE-2024-8176 # fixed in 2.7.0
EXPAT_IGNORE_CVES += CVE-2026-93990 # fixed in 2.8.5
EXPAT_IGNORE_CVES += CVE-2026-76641 # fixed in 2.8.4
EXPAT_IGNORE_CVES += CVE-2026-137992 # parameter entity handling; only our own configuration files are parsed: not reachable
EXPAT_IGNORE_CVES += CVE-2026-141595 # only our own configuration files are parsed: not reachable
EXPAT_IGNORE_CVES += CVE-2026-141596 # needs a parser suspended with XML_StopParser, which no user does: not reachable
EXPAT_IGNORE_CVES += CVE-2026-154165 # external entity subparsers, which no user creates: not reachable

# hostapd and wpa_supplicant 2.12, unpatched. Built without WPA3 (DPP, SAE, OWE), WPS, EAP and
# mesh; wpa_supplicant also without AP or P2P. hostapd only serves the setup network
# (app/internal/wifi/ap.go): open 802.11g, no wpa= line and no mld_ap.
HOSTAPD_IGNORE_CVES += CVE-2026-149800 # DPP: BR2_PACKAGE_HOSTAPD_WPA3 off
WPA_SUPPLICANT_IGNORE_CVES += CVE-2026-149800 # DPP: BR2_PACKAGE_WPA_SUPPLICANT_WPA3 off
HOSTAPD_IGNORE_CVES += CVE-2026-151535 # OWE: BR2_PACKAGE_HOSTAPD_WPA3 off
HOSTAPD_IGNORE_CVES += CVE-2026-162448 # SAE: BR2_PACKAGE_HOSTAPD_WPA3 off
HOSTAPD_IGNORE_CVES += CVE-2026-156776 # EAP server: BR2_PACKAGE_HOSTAPD_EAP off
HOSTAPD_IGNORE_CVES += CVE-2026-156770 # AP MLD only; the setup network never sets mld_ap: not reachable
HOSTAPD_IGNORE_CVES += CVE-2026-156773 # AP MLD only; the setup network never sets mld_ap: not reachable
WPA_SUPPLICANT_IGNORE_CVES += CVE-2026-78807 # fixed in 2.12

# BusyBox 1.37.0: Buildroot's busybox.config with os/board/rootfs/busybox.fragment.
BUSYBOX_IGNORE_CVES += CVE-2026-29004 # udhcpc6: CONFIG_UDHCPC6 off
BUSYBOX_IGNORE_CVES += CVE-2026-124741 # udhcpc6: CONFIG_UDHCPC6 off
BUSYBOX_IGNORE_CVES += CVE-2026-88830 # TLS: CONFIG_TLS off and CONFIG_SSL_CLIENT off
BUSYBOX_IGNORE_CVES += CVE-2026-88832 # volume_id romfs: CONFIG_FEATURE_VOLUMEID_ROMFS off
BUSYBOX_IGNORE_CVES += CVE-2026-88829 # httpd: CONFIG_HTTPD off
BUSYBOX_IGNORE_CVES += CVE-2026-124739 # httpd: CONFIG_HTTPD off
BUSYBOX_IGNORE_CVES += CVE-2026-157324 # httpd CGI: CONFIG_HTTPD off
BUSYBOX_IGNORE_CVES += CVE-2026-90954 # dpkg-deb: CONFIG_DPKG_DEB off
BUSYBOX_IGNORE_CVES += CVE-2026-124737 # tftp: CONFIG_TFTP off
BUSYBOX_IGNORE_CVES += CVE-2026-136411 # tftpd: CONFIG_TFTPD off
BUSYBOX_IGNORE_CVES += CVE-2026-124747 # wget FTP resume; every wget in the image fetches http://127.0.0.1: not reachable

# U-Boot 2026.07 (soundtap-bootloaders): the SPL has no network and loads no FIT; the shipped
# U-Boot's network is reached only from its console over a cable.
HOST_SOUNDTAP_BOOTLOADERS_IGNORE_CVES += CVE-2026-15390 # CONFIG_IP_DEFRAG off
HOST_SOUNDTAP_BOOTLOADERS_IGNORE_CVES += CVE-2026-71971 # CONFIG_IP_DEFRAG off
HOST_SOUNDTAP_BOOTLOADERS_IGNORE_CVES += CVE-2026-74220 # NFS: CONFIG_CMD_NFS off
HOST_SOUNDTAP_BOOTLOADERS_IGNORE_CVES += CVE-2026-74221 # NFS: CONFIG_CMD_NFS off
HOST_SOUNDTAP_BOOTLOADERS_IGNORE_CVES += CVE-2026-74222 # lwIP wget: CONFIG_NET_LWIP off
HOST_SOUNDTAP_BOOTLOADERS_IGNORE_CVES += CVE-2026-74225 # DHCPv6: CONFIG_IPV6 off
HOST_SOUNDTAP_BOOTLOADERS_IGNORE_CVES += CVE-2025-70290 # ZFS metadata; fixed in 2026.04
HOST_SOUNDTAP_BOOTLOADERS_IGNORE_CVES += CVE-2025-70293 # ext4fs_get_bgdtable; fixed in 2026.04
HOST_SOUNDTAP_BOOTLOADERS_IGNORE_CVES += CVE-2026-162430 # FIT signatures: the shipped U-Boot verifies none (uboot.config) and the SPL has CONFIG_SPL_LOAD_FIT off: not reachable

# util-linux 2.40.4: only libuuid is built (--disable-all-programs).
UTIL_LINUX_IGNORE_CVES += CVE-2026-78410 # mount: BR2_PACKAGE_UTIL_LINUX_MOUNT off
UTIL_LINUX_IGNORE_CVES += CVE-2026-53612 # mount: BR2_PACKAGE_UTIL_LINUX_MOUNT off
UTIL_LINUX_IGNORE_CVES += CVE-2026-53613 # mount: BR2_PACKAGE_UTIL_LINUX_MOUNT off
UTIL_LINUX_IGNORE_CVES += CVE-2026-53614 # mount: BR2_PACKAGE_UTIL_LINUX_MOUNT off
UTIL_LINUX_IGNORE_CVES += CVE-2026-76642 # libmount: BR2_PACKAGE_UTIL_LINUX_LIBMOUNT off
UTIL_LINUX_IGNORE_CVES += CVE-2026-53615 # libblkid: BR2_PACKAGE_UTIL_LINUX_LIBBLKID off

# dropbear 2026.93 is only in alpha images (production.fragment leaves it out), where it signs
# with its Ed25519 host key alone.
DROPBEAR_IGNORE_CVES += CVE-2026-146431 # ECDSA signing only: not reachable
DROPBEAR_IGNORE_CVES += CVE-2026-151151 # scp receiving files; nothing on the speaker fetches with scp, and a copy to it comes from root logged in already: not reachable

BOOST_IGNORE_CVES += CVE-2026-136911 # Boost.JSON: BR2_PACKAGE_BOOST_JSON off
LIBZLIB_IGNORE_CVES += CVE-2026-85091 # fixed before 1.4 (upstream df84af25)
PCRE2_IGNORE_CVES += CVE-2026-103111 # fixed in 10.49
PCRE2_IGNORE_CVES += CVE-2026-86145 # fixed in 10.48

# ffmpeg 9.1, found by name (the parts below are left out, like the filters above).
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-154752 # fixed in 9.1
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-73681 # ffmpeg decoders zlib, mszh not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-38346 # ffmpeg library swscale not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-38348 # ffmpeg library swscale not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-38344 # ffmpeg library swscale not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-38347 # ffmpeg library swscale not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2025-9951 # ffmpeg decoder jpeg2000 not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-38349 # ffmpeg library swscale not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-38350 # ffmpeg library swscale not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2025-52290 # ffmpeg decoder h264 not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-145314 # ffmpeg decoders mpeg1video, mpeg2video not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-154747 # ffmpeg decoder vp9 not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-154754 # ffmpeg decoder av1 not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-154760 # ffmpeg muxer hls not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-154761 # ffmpeg muxer mpegts not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-156392 # ffmpeg filter nlmeans_opencl not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-156398 # ffmpeg filter deshake_opencl not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-156401 # ffmpeg filter chromakey_cuda not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-156402 # ffmpeg filter avsynctest not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-156404 # ffmpeg filter siti not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-156405 # ffmpeg filter afir not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-156408 # ffmpeg filter lensfun not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-156410 # ffmpeg filter asoftclip not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-156414 # ffmpeg filter morpho not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-156416 # ffmpeg filter blurdetect not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-156417 # ffmpeg filter whisper not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-161865 # ffmpeg filter colormatrix not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-161866 # ffmpeg filter fieldhint not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-58049 # ffmpeg decoder rasc not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-75141 # ffmpeg muxers flv, matroska, mov, mxf, rtp not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-75142 # ffmpeg muxers mpeg1system, mpeg1vcd, mpeg2dvd, mpeg2svcd, mpeg2vob not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-75143 # ffmpeg protocol librist not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-75144 # ffmpeg muxer rtp not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-75146 # ffmpeg demuxer dash not built
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-8461 # ffmpeg decoder magicyuv not built

# Records NVD found by a package's name that are about another product.
BLUEZ5_UTILS_IGNORE_CVES += CVE-2010-20007 # Seagull FTP Client: another product
BOOST_IGNORE_CVES += CVE-2023-38297 # Android app com.factory.mmigroup: another product
BOOST_IGNORE_CVES += CVE-2024-25253 # Driver Booster: another product
BOOST_IGNORE_CVES += CVE-2024-31682 # Phone Cleaner: Boost & Clean: another product
BOOST_IGNORE_CVES += CVE-2024-33218 # ASUS USB 3.0 Boost driver: another product
BOOST_IGNORE_CVES += CVE-2024-45489 # Arc browser: another product
BOOST_IGNORE_CVES += CVE-2024-8757 # WP Post Author: another product
BOOST_IGNORE_CVES += CVE-2026-103896 # 10Web Booster: another product
BOOST_IGNORE_CVES += CVE-2026-105393 # Asset CleanUp: Page Speed Booster: another product
BOOST_IGNORE_CVES += CVE-2026-107742 # 10Web Booster: another product
BOOST_IGNORE_CVES += CVE-2026-108587 # 10Web Booster: another product
BOOST_IGNORE_CVES += CVE-2026-124410 # wpLingua: another product
BOOST_IGNORE_CVES += CVE-2026-129001 # Asset CleanUp: Page Speed Booster: another product
BOOST_IGNORE_CVES += CVE-2026-13354 # Asset CleanUp: Page Speed Booster: another product
BOOST_IGNORE_CVES += CVE-2026-13440 # StoreGrowth for WooCommerce: another product
BOOST_IGNORE_CVES += CVE-2026-135169 # msgpack-c (C++): another product
BOOST_IGNORE_CVES += CVE-2026-144347 # wpLingua: another product
BOOST_IGNORE_CVES += CVE-2026-158299 # DStarGateway: another product
BOOST_IGNORE_CVES += CVE-2026-32555 # Boost plugin for WordPress: another product
BOOST_IGNORE_CVES += CVE-2026-32556 # Boost plugin for WordPress: another product
BOOST_IGNORE_CVES += CVE-2026-39750 # StoreGrowth for WooCommerce: another product
BOOST_IGNORE_CVES += CVE-2026-42718 # Booster for WooCommerce: another product
BOOST_IGNORE_CVES += CVE-2026-56027 # Booster for WooCommerce: another product
BOOST_IGNORE_CVES += CVE-2026-66466 # StoreGrowth for WooCommerce: another product
BOOST_IGNORE_CVES += CVE-2026-66571 # Asset CleanUp: Page Speed Booster: another product
BOOST_IGNORE_CVES += CVE-2026-7252 # WP-Optimize: another product
BOOST_IGNORE_CVES += CVE-2026-7637 # Boost plugin for WordPress: another product
BOOST_IGNORE_CVES += CVE-2026-87915 # Popup Maker: another product
BOOST_IGNORE_CVES += CVE-2026-8848 # Popup Maker: another product
BOOST_IGNORE_CVES += CVE-2026-9010 # Boost plugin for WordPress: another product
BOOST_IGNORE_CVES += CVE-2026-94121 # 10Web Booster: another product
BOOST_IGNORE_CVES += CVE-2026-95528 # Core Web Vitals & PageSpeed Booster: another product
BOOST_IGNORE_CVES += CVE-2026-97277 # Social Boost: another product
BUSYBOX_IGNORE_CVES += CVE-2026-131818 # a ChargePoint charger's setuid BusyBox: another product
BUSYBOX_IGNORE_CVES += CVE-2026-140044 # Alpine's busybox-extras OpenRC service: another product
BUSYBOX_IGNORE_CVES += CVE-2026-159545 # D-Link DIR-X3000Z: another product
BUSYBOX_IGNORE_CVES += CVE-2026-72840 # OpenWrt LuCI: another product
DBUS_IGNORE_CVES += CVE-2016-15045 # Deepin lastore-daemon: another product
DBUS_IGNORE_CVES += CVE-2023-50700 # Deepin dde-file-manager: another product
DBUS_IGNORE_CVES += CVE-2024-2746 # dnf5 daemon: another product
DBUS_IGNORE_CVES += CVE-2024-5148 # gnome-remote-desktop: another product
DBUS_IGNORE_CVES += CVE-2024-52336 # TuneD: another product
DBUS_IGNORE_CVES += CVE-2025-23222 # Deepin dde-api-proxy: another product
DBUS_IGNORE_CVES += CVE-2025-3931 # Yggdrasil (Red Hat): another product
DBUS_IGNORE_CVES += CVE-2025-66005 # InputPlumber: another product
DBUS_IGNORE_CVES += CVE-2025-8067 # UDisks: another product
DBUS_IGNORE_CVES += CVE-2026-115538 # Moby / Docker Engine: another product
DBUS_IGNORE_CVES += CVE-2026-123177 # dnf5daemon-server: another product
DBUS_IGNORE_CVES += CVE-2026-132858 # GDM: another product
DBUS_IGNORE_CVES += CVE-2026-133845 # Flatpak (flatpak-portal): another product
DBUS_IGNORE_CVES += CVE-2026-144748 # dnf5: another product
DBUS_IGNORE_CVES += CVE-2026-144981 # dnf5: another product
DBUS_IGNORE_CVES += CVE-2026-154959 # TeamViewer for Linux: another product
DBUS_IGNORE_CVES += CVE-2026-155683 # accountsservice: another product
DBUS_IGNORE_CVES += CVE-2026-25710 # plasma-login-manager (KDE): another product
DBUS_IGNORE_CVES += CVE-2026-35048 # Piwigo: another product
DBUS_IGNORE_CVES += CVE-2026-39959 # Tmds.DBus (.NET): another product
DBUS_IGNORE_CVES += CVE-2026-48700 # PCManFM-Qt: another product
DBUS_IGNORE_CVES += CVE-2026-53657 # Lima: another product
DBUS_IGNORE_CVES += CVE-2026-54228 # ABRT (abrt-dbus): another product
DBUS_IGNORE_CVES += CVE-2026-54229 # ABRT (abrt-dbus): another product
DBUS_IGNORE_CVES += CVE-2026-61898 # accountsservice (Ubuntu): another product
DBUS_IGNORE_CVES += CVE-2026-73849 # Emlog: another product
DBUS_IGNORE_CVES += CVE-2026-7867 # udisks2: another product
DBUS_IGNORE_CVES += CVE-2026-88924 # gvfs (gvfsd-admin): another product
DBUS_IGNORE_CVES += CVE-2026-94422 # xdg-dbus-proxy: another product
DBUS_IGNORE_CVES += CVE-2026-96424 # lomiri-upload-manager: another product
DROPBEAR_IGNORE_CVES += CVE-2025-30095 # VyOS / Debian live-build: another product
DROPBEAR_IGNORE_CVES += CVE-2026-1803 # Ziroom ZHOME A0101: another product
EXPAT_IGNORE_CVES += CVE-2026-115775 # Twisted (Python): another product
EXPAT_IGNORE_CVES += CVE-2026-149992 # XML::Parser (Perl): another product
EXPAT_IGNORE_CVES += CVE-2026-90648 # WebAssembly wabt (wasm2c): another product
FLAC_IGNORE_CVES += CVE-2026-109226 # SGLang: another product
FLAC_IGNORE_CVES += CVE-2026-4732 # tildearrow Furnace: another product
FLAC_IGNORE_CVES += CVE-2026-81692 # openssl_encrypt (Python): another product
HOSTAPD_IGNORE_CVES += CVE-2025-60017 # Unitree robots: another product
HOST_SOUNDTAP_BOOTLOADERS_IGNORE_CVES += CVE-2019-6268 # a RAD SecFlow-2 switch's web server: another product
HOST_SOUNDTAP_BOOTLOADERS_IGNORE_CVES += CVE-2026-119740 # a Nexbox TV box's open UART console: another product
IW_IGNORE_CVES += CVE-2020-37255 # WordPress Time Capsule: another product
IW_IGNORE_CVES += CVE-2026-125791 # iWorks Orphans: another product
IW_IGNORE_CVES += CVE-2026-142352 # InHand IR302/IR305/IR315 routers: another product
IW_IGNORE_CVES += CVE-2026-156847 # iwd: another product
IW_IGNORE_CVES += CVE-2026-49866 # js-libp2p gossipsub: another product
IW_IGNORE_CVES += CVE-2026-6510 # InfusedWoo Pro: another product
JSON_C_IGNORE_CVES += CVE-2026-61738 # SOCFortress CoPilot: another product
LIBGLIB2_IGNORE_CVES += CVE-2025-13502 # WebKitGTK / WPE WebKit: another product
LIBGLIB2_IGNORE_CVES += CVE-2025-7345 # gdk-pixbuf's JPEG loader passes a wrong length to GLib's g_base64_encode_step; fixed in gdk-pixbuf: another product
LIBGLIB2_IGNORE_CVES += CVE-2026-103963 # glib-networking: another product
LIBGLIB2_IGNORE_CVES += CVE-2026-114111 # sharp (npm): another product
LIBGLIB2_IGNORE_CVES += CVE-2026-114112 # sharp (npm) / libheif: another product
LIBGLIB2_IGNORE_CVES += CVE-2026-120506 # orjson: another product
LIBGLIB2_IGNORE_CVES += CVE-2026-123615 # imgproxy: another product
LIBGLIB2_IGNORE_CVES += CVE-2026-123771 # EV::ClickHouse (Perl): another product
LIBGLIB2_IGNORE_CVES += CVE-2026-123776 # RRD::CGI::Image (Perl): another product
LIBGLIB2_IGNORE_CVES += CVE-2026-126610 # hMailServer (Progressive Robot): another product
LIBGLIB2_IGNORE_CVES += CVE-2026-135055 # WebKitGTK: another product
LIBGLIB2_IGNORE_CVES += CVE-2026-150185 # PHP: another product
LIBGLIB2_IGNORE_CVES += CVE-2026-163044 # glib-networking's OpenSSL backend: another product
LIBGLIB2_IGNORE_CVES += CVE-2026-18220 # binutils: another product
LIBGLIB2_IGNORE_CVES += CVE-2026-45044 # RustFS: another product
LIBGLIB2_IGNORE_CVES += CVE-2026-54169 # EVerest: another product
LIBGLIB2_IGNORE_CVES += CVE-2026-55889 # xdg-desktop-portal: another product
LIBGLIB2_IGNORE_CVES += CVE-2026-72852 # hank-ai/darknet: another product
LIBGLIB2_IGNORE_CVES += CVE-2026-73194 # Perl DBI: another product
LIBGLIB2_IGNORE_CVES += CVE-2026-96280 # flatpak: another product
LIBOPENSSL_IGNORE_CVES += CVE-2022-4991 # Tychon: another product
LIBOPENSSL_IGNORE_CVES += CVE-2023-24010 # DDS implementations (ROS 2): another product
LIBOPENSSL_IGNORE_CVES += CVE-2023-24011 # DDS implementations (ROS 2): another product
LIBOPENSSL_IGNORE_CVES += CVE-2023-24012 # DDS implementations (ROS 2): another product
LIBOPENSSL_IGNORE_CVES += CVE-2023-46809 # Node.js: another product
LIBOPENSSL_IGNORE_CVES += CVE-2024-0394 # Rapid7 Minerva Armor: another product
LIBOPENSSL_IGNORE_CVES += CVE-2024-2658 # FlexNet Publisher: another product
LIBOPENSSL_IGNORE_CVES += CVE-2024-28885 # Intel QAT Engine for OpenSSL: another product
LIBOPENSSL_IGNORE_CVES += CVE-2024-31074 # Intel QAT Engine for OpenSSL: another product
LIBOPENSSL_IGNORE_CVES += CVE-2024-33617 # Intel QAT Engine for OpenSSL: another product
LIBOPENSSL_IGNORE_CVES += CVE-2024-37305 # oqs-provider: another product
LIBOPENSSL_IGNORE_CVES += CVE-2025-27237 # Zabbix Agent (Windows): another product
LIBOPENSSL_IGNORE_CVES += CVE-2025-45765 # ruby-jwt: another product
LIBOPENSSL_IGNORE_CVES += CVE-2025-47276 # Actualizer: another product
LIBOPENSSL_IGNORE_CVES += CVE-2025-53841 # Akamai Guardicore Agent (Windows): another product
LIBOPENSSL_IGNORE_CVES += CVE-2025-62628 # AMD tools: another product
LIBOPENSSL_IGNORE_CVES += CVE-2025-67900 # NXLog Agent: another product
LIBOPENSSL_IGNORE_CVES += CVE-2025-69217 # coturn: another product
LIBOPENSSL_IGNORE_CVES += CVE-2025-8069 # AWS Client VPN (Windows): another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-100720 # Froxlor: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-105031 # Apache Qpid Proton C: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-105794 # MsQuic: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-111878 # curl: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-111952 # curl: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-113812 # Perl Mozilla::CA: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-114032 # Illumio VEN: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-116540 # netty-tcnative: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-119170 # CPython: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-120534 # ACF Extended PRO: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-124297 # Perl Net::Server: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-124303 # Perl Net::Server: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-125368 # OmniAgent: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-126051 # Node.js: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-126609 # hMailServer on Windows (Progressive Robot): another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-126621 # hMailServer on Windows (Progressive Robot): another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-126708 # Eclipse Mosquitto: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-128090 # PHP: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-13447 # Mstore Api: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-1357 # WPvivid Backup: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-143948 # Node.js: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-144689 # RNP: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-146568 # Envoy: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-147407 # Netty: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-15707 # a Windows program's OpenSSL search path: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-15981 # a WordPress SAML plugin: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-163044 # glib-networking's OpenSSL backend: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-163720 # uFTP: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-34054 # vcpkg: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-37554 # Vanetza V2X: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-41447 # FirmaCheck (Windows): another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-4158 # KeePassXC: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-41859 # BOSH: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-41860 # BOSH: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-42327 # rust-openssl (Rust crate), which librespot's rustls build does not compile: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-44699 # LibJWT: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-45221 # Konga: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-45363 # ruby-jwt: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-52767 # YesWiki: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-59825 # Mastodon: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-60037 # MB connect line mbCONNECT24/mymbCONNECT24: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-60038 # MB connect line mbCONNECT24/mymbCONNECT24: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-62243 # Netty: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-69247 # pyca cryptography: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-6958 # Acunetix (Windows): another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-73214 # coturn: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-7373 # Metasploit Pro: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-77998 # miniOrange SAML for Joomla: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-81682 # openssl_encrypt (Python): another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-81687 # openssl_encrypt (Python): another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-81692 # openssl_encrypt (Python): another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-81697 # openssl_encrypt (Python): another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-81707 # openssl_encrypt (Python): another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-81718 # openssl_encrypt (Python): another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-82509 # V's net.http: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-8721 # Crypt::OpenSSL::PKCS12 (Perl): another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-89281 # Apache Lounge httpd for Windows: another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-92939 # vm2 (Node.js): another product
LIBOPENSSL_IGNORE_CVES += CVE-2026-9661 # Poste Italiane FIRMAOK! (Windows): another product
LIBZLIB_IGNORE_CVES += CVE-2025-4640 # Point Cloud Library's bundled zlib: another product
LIBZLIB_IGNORE_CVES += CVE-2026-102664 # ProxySQL: another product
LIBZLIB_IGNORE_CVES += CVE-2026-103025 # imagemeta (Go): another product
LIBZLIB_IGNORE_CVES += CVE-2026-114102 # adm-zip (Node.js): another product
LIBZLIB_IGNORE_CVES += CVE-2026-129182 # another runtime: another product
LIBZLIB_IGNORE_CVES += CVE-2026-136329 # GIMP: another product
LIBZLIB_IGNORE_CVES += CVE-2026-136904 # POCO: another product
LIBZLIB_IGNORE_CVES += CVE-2026-140011 # permessage-deflate (Ruby): another product
LIBZLIB_IGNORE_CVES += CVE-2026-140229 # node-tar: another product
LIBZLIB_IGNORE_CVES += CVE-2026-144697 # rnp: another product
LIBZLIB_IGNORE_CVES += CVE-2026-162048 # node-tar: another product
LIBZLIB_IGNORE_CVES += CVE-2026-162250 # ws (Node.js): another product
LIBZLIB_IGNORE_CVES += CVE-2026-18212 # Keycloak: another product
LIBZLIB_IGNORE_CVES += CVE-2026-29035 # CivetWeb: another product
LIBZLIB_IGNORE_CVES += CVE-2026-35469 # spdystream (Go): another product
LIBZLIB_IGNORE_CVES += CVE-2026-43970 # cowlib (Erlang): another product
LIBZLIB_IGNORE_CVES += CVE-2026-47321 # another product's compression filter: another product
LIBZLIB_IGNORE_CVES += CVE-2026-62292 # libheif: another product
LIBZLIB_IGNORE_CVES += CVE-2026-68911 # Nicotine+: another product
LIBZLIB_IGNORE_CVES += CVE-2026-73681 # FFmpeg's LCL decoder: another product
LIBZLIB_IGNORE_CVES += CVE-2026-74767 # Pandora: another product
LIBZLIB_IGNORE_CVES += CVE-2026-84384 # libheif: another product
LIBZLIB_IGNORE_CVES += CVE-2026-87776 # compression (Node.js): another product
LIBZLIB_IGNORE_CVES += CVE-2026-91135 # Apache Thrift: another product
LIBZLIB_IGNORE_CVES += CVE-2026-92000 # adm-zip (Node.js): another product
LIBZLIB_IGNORE_CVES += CVE-2026-93471 # esaml (Erlang): another product
LIBZLIB_IGNORE_CVES += CVE-2026-97200 # hackney: another product
MUSL_IGNORE_CVES += CVE-2026-120506 # orjson (Python): another product
MUSL_IGNORE_CVES += CVE-2026-146756 # ser2net's admin port format string: another product
MUSL_IGNORE_CVES += CVE-2026-54169 # EVerest, which names musl only as a test environment: another product
MUSL_IGNORE_CVES += CVE-2026-55213 # h2o's HTTP/3 QPACK alloca, beyond musl's thread stack: another product
PCRE2_IGNORE_CVES += CVE-2026-125400 # Ettercap: another product
PCRE2_IGNORE_CVES += CVE-2026-61619 # OWASP CRS: another product
POPT_IGNORE_CVES += CVE-2026-152492 # Poptics: another product
READLINE_IGNORE_CVES += CVE-2024-54661 # socat: another product
READLINE_IGNORE_CVES += CVE-2026-16760 # fickling: another product
READLINE_IGNORE_CVES += CVE-2026-63442 # OPNsense: another product
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2024-58286 # dizqueTV: another product
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2025-25286 # Islandora Crayfish: another product
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-10195 # a WordPress plugin: another product
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-102608 # ZoneMinder: another product
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-102834 # JavaCV: another product
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-109311 # vLLM: another product
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-110644 # nodejs-whisper: another product
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-110645 # video-stitch (Node.js): another product
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-110649 # Stills (Node.js): another product
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-110650 # thumbnail (Python): another product
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-114523 # a Drupal module: another product
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-126186 # Rails Active Storage: another product
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-148127 # MediaChips: another product
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-14863 # FileRun: another product
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-151496 # AVideo: another product
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-48793 # Jellyfin: another product
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-55173 # AVideo: another product
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-63305 # AVideo: another product
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-67827 # ZLMediaKit: another product
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-73680 # Cockpit CMS: another product
SOUNDTAP_FFMPEG_IGNORE_CVES += CVE-2026-85696 # SadTalker: another product
WPA_SUPPLICANT_IGNORE_CVES += CVE-2026-121689 # FrodoBots EarthRover Mini+: another product
