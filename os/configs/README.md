# SoundTap configurations

`soundtap_defconfig` is the only profile: one kernel, one root filesystem and the one SPL and
U-Boot, for every supported speaker. `make os` builds it and `make stu` packages it;
`os/board/image/README.md` has the details.
