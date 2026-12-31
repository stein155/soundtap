# Compatibility

The Bose SoundTouch models SoundTap installs on. Check the series as well as the model before
[installing](install.md).

| Bose SoundTouch model | |
| --- | --- |
| SoundTouch 10 | Tested on hardware |
| SoundTouch 20 Series I | Tested on hardware |
| SoundTouch 20 Series II | Tested on hardware |
| SoundTouch 300 | Tested on hardware |
| Wireless Link adapter | Tested on hardware |
| SoundTouch 20 Series III | Not tested yet |
| SoundTouch 30 Series I, II and III | Not tested yet |
| SoundTouch Portable | Preview, not validated |
| SoundTouch SA-5 | Preview, not validated |
| SoundTouch adapter for SA-4, Stereo JC, Wave, CineMate, VideoWave and Lifestyle 135, 235, 525 and 535 (on a Lifestyle, the older adapter only) | Preview, not validated |

**Tested on hardware** means that someone has shown that SoundTap works on the model. Which
release tests passed on it is in [what we tested](../hardware/tested.md); what has run on it,
and on which build, is in the [hardware test](../hardware/hardware-test.md#feature-evidence-by-model).
What SoundTap does on each of these models is under [what works on which model](features.md).

<a id="not-tested-yet"></a>

**Not tested yet** means that SoundTap installs on the model from the same package as on the tested
ones, but that nobody has run it on one. It was worked out from Bose's own software, and only the
installation itself has been tried, in a simulator. Sound, radio, buttons, lamps or the display may
be wrong. So the installers say this first and ask once more, and SoundTap stays on trial until you
approve it:

- After the installation, open the speaker's page or the SoundTap app and answer whether sound
  and network work. Say that they do, and SoundTap stays, also after later updates. Do you have
  other speakers with SoundTap? Update those first, or open the new speaker's own address: a page
  from an older SoundTap does not ask.
- Say that they do not, confirm it with a button on the speaker, and it goes back to the software it ran
  before: after a first installation that is Bose's.
- Without an answer within 24 hours, or without a network in the first hour after switching on, it
  goes back by itself. Both count from the moment the speaker gets power or restarts, not from
  standby, and the fifth start without an answer goes back too. The hour also runs out when only
  your router was off. Once the speaker has been on your network after switching on, a later
  outage does not send it back.
- After going back, a SoundTouch 30 Series I or II can be off the network for about 12 minutes while
  Bose's software updates the network chip. Leave it powered; it should then join the Wi-Fi network
  Bose's software was on before, and only a changed network needs setting up again in the Bose app.
  Nobody has tried this on a SoundTouch 30 yet; it is what a SoundTouch 20 does.

Tell us how it went, good or bad, with a
[device report](https://github.com/stein155/soundtap/issues/new?template=device.yml): a model
is called tested only once someone has shown that it works.

A **preview** model installs only from the release's preview package, `SoundTap-X.Y.Z-preview.stu`,
when it is picked by name and confirmed as a preview ([installing](install.md#1-which-speaker-you-have)).

SoundTap does not install on the Lifestyle 600/650 module or on the newer Lifestyle Bluetooth
adapter: the module has no way back to Bose, and the installers cannot tell the adapter from it.

For a model not listed here, [share its device details](https://github.com/stein155/soundtap/issues/new?template=device.yml)
before installing anything.
