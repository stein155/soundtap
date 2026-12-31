# Installing SoundTap

SoundTap is firmware for Bose SoundTouch speakers. This guide covers installation, Wi-Fi
setup, updates and returning to Bose software. Allow about twenty minutes and have a phone
or computer ready.

You do not need to download an app. Once SoundTap is on your speaker, open
**http://soundtap.local** in any browser on the same Wi-Fi. That is the whole SoundTap app.

> [!WARNING]
> **Installing SoundTap replaces everything on the speaker**,
> including the part that starts it (the bootloader). There is a way back: the speaker's
> Updates page takes Bose's own update file and puts Bose's software back. Keep that file
> before you start ([step 2](#2-what-you-need)). A speaker that no longer starts at all needs
> a technical rescue. Read
> [Going back to Bose](#going-back-to-bose) **before** you start. If returning to Bose matters
> to you, do not start with your only speaker.

| Step | What it is |
| --- | --- |
| [1. Which speaker you have](#1-which-speaker-you-have) | The supported models and the Bose software each needs |
| [2. What you need](#2-what-you-need) | The speaker, a computer or phone, and Bose's own update file for the way back |
| [3. Install automatically](#3-install-automatically) | The Android app, the free web installer or one line on a computer |
| [4. Without internet: upload the file](#4-without-internet-upload-the-file) | When the speaker has no internet or step 3 did not work: a phone and the package |
| [5. What happens next](#5-what-happens-next) | Leave it powered; it joins your Wi-Fi and you open `http://soundtap.local` |
| [6. Going back to Bose](#6-going-back-to-bose) | Bose's own update file on the speaker's Updates page |

From Bose's software, SoundTap installs only through steps 3 and 4. A [USB stick](#usb-stick)
does not install SoundTap on a speaker that still runs Bose: there it only puts Bose's own file
on. Once SoundTap runs, its own stick route can put a SoundTap release or Bose's file back. The
Wireless Link has no stick route: it uses ROM USB with SoundTap's own `soundtap-recovery` tool.

Also in this guide: [Updating](#updating) · [Buttons that always work](#buttons-that-always-work) ·
[SoundTouch 300](#soundtouch-300) · [USB stick](#usb-stick) ·
[When something goes wrong](#when-something-goes-wrong).

## 1. Which speaker you have

<a id="before-you-start"></a>
<a id="which-bose-software"></a>

Check the [supported models](compatibility.md) first. [Step 4](#4-without-internet-upload-the-file) shows the
setup-mode gesture for the SoundTouch 10 and 20. For other models, see Bose's manual.
[Step 5](#5-what-happens-next) shows what to expect as the speaker starts.

The installers do not check which Bose software the speaker runs. SoundTap installs from these
versions; Bose's last release, 27.0.6, works on every supported model. If an install from older
software does not start, update Bose in the Bose app and try again.

| Model | Oldest Bose software to install from |
| --- | --- |
| SoundTouch Wireless Link adapter | 20.0.6 |
| SoundTouch 10 | 22.0.3 |
| SoundTouch 20 (Series I or II) | 27.0.6 |
| SoundTouch 300 | 27.0.6 |

The SoundTouch 20 Series II uses the Series I instructions.
Installers identify Series III by the module reported by Bose software.

<a id="not-tested-yet"></a>

**Not tested yet: SoundTouch 20 Series III and every SoundTouch 30.** SoundTap installs on these
from the ordinary package, but [nobody has run it on one yet](compatibility.md#not-tested-yet).
Update Bose's software to 27.0.6 first. In the install scripts, type the number of the speaker in the
list, then type `untested`. After the installation the speaker asks you whether sound and network
work: see [What happens next](#5-what-happens-next).
If an installer says that the newest release does not install on your model yet, wait for the next one;
nothing was changed on the speaker.

**Previews.** Check the [compatibility list](compatibility.md) before continuing.
SoundTap for these models is worked out from Bose's software, and a preview may have no working
way back. Previews require Bose software 27.0.6. In the install scripts, type the model number shown in the list, then type `preview`.

Once confirmed, the installers send the speaker to the preview feed, which names the release's
preview package, `SoundTap-X.Y.Z-preview.stu`: the same system with an installer that also
installs on previews, while the ordinary package refuses them.

The installers refuse the Lifestyle 600/650 module. The code carries it, but it has no
recovery gesture at all, in Bose's software or SoundTap's. A Lifestyle with the newer (Bluetooth)
adapter reports the same module, and the installers cannot tell the two apart, so they refuse
that adapter too; only a Lifestyle with the older adapter is offered as a preview.

## 2. What you need

- a [listed SoundTouch model](compatibility.md) that the installer accepts, running the
  [Bose software](#which-bose-software) described above. If it already runs SoundTap,
  skip to [Updating](#updating);
- the speaker plugged in, with its power cable within reach;
- for [step 3](#3-install-automatically): a phone or computer on the same Wi-Fi as the speaker.
  For the command below the speaker also needs internet access;
- for [step 4](#4-without-internet-upload-the-file): a phone or computer with a web browser;
- for [the way back](#6-going-back-to-bose): Bose's own update file for your model, saved
  before you start (below).

<a id="save-boses-update-file"></a>

### Save Bose's update file for your model

SoundTap does not ship Bose's software, and the way back to Bose needs Bose's own update file
for your model (`Update.stu`). Get it before you install and keep it somewhere safe: without
it, you have no way back to Bose's software. No copy yet? Bose's update files are kept in a public
[archive on archive.org](https://archive.org/download/bose-soundtouch-software-and-firmware/Firmware/), run by neither Bose nor SoundTap: take
the file for your own model.

### Know what happens

Every route ends at Bose's own updater, which installs SoundTap. Once SoundTap runs, every
later update installs from the speaker's own web page: *Update* asks once and then installs a
new release, and the speaker restarts into it by itself. A file you upload there waits for one press on
the speaker.

## 3. Install automatically

<a id="route-1-the-installer"></a>
<a id="install-from-the-update-server"></a>

Both routes put the same SoundTap on your speaker.

- The optional [Android app on Google Play](https://play.google.com/store/apps/details?id=app.soundtap)
  is the easiest way to install and can control your speaker too.
- On Windows, [SoundTap for SoundTouch in the Microsoft Store](https://apps.microsoft.com/detail/9p9xnv4phv3n) does the same from your
  computer. The `-setup.exe` on the [releases](https://github.com/stein155/soundtap/releases)
  page is the direct download.
- The [free web installer](https://stein155.github.io/soundtap/installer/) does the same job
  from any phone or computer, including an iPhone.

SoundTap and its apps are free.

Follow the steps for your speaker, then go on with [What happens next](#5-what-happens-next).

### From a computer on the same Wi-Fi

The speaker stays on your Wi-Fi and downloads SoundTap itself. You do not download a package.

1. On a computer on the same network, paste one line into Terminal (macOS, Linux) or
   PowerShell (Windows):

   macOS and Linux

   ```sh
   curl -fsSL https://stein155.github.io/soundtap/installer/install.sh | sh
   ```

   Windows (PowerShell)

   ```powershell
   irm https://stein155.github.io/soundtap/installer/install.ps1 | iex
   ```

   It lists every speaker on your network that still runs Bose's software, asks which ones
   get SoundTap and changes only those; nothing is installed on the computer. It skips
   models that are not supported, saying so.
   Then it asks each speaker to download SoundTap from GitHub itself and follows the install
   through the speaker's own status. Bose's software can only open GitHub's https address when
   the speaker's clock is right, and a speaker that lost power starts at 2015 until the speaker
   has set its clock itself, usually within a minute. The command reads the speaker's clock
   first and waits until it is right ("the speaker's clock is not set yet"); after about ten
   minutes it stops and says so. Then check that the speaker has internet access, unplug it for
   ten seconds, plug it in again, wait two minutes and run the command again.
2. Go on with [What happens next](#5-what-happens-next).

> [!NOTE]
> The update server answers with the newest published SoundTap release.

## 4. Without internet: upload the file

<a id="route-2-upload-to-port-17008"></a>
<a id="fallback-upload-to-port-17008"></a>

Use this when the speaker has no internet or step 3 did not work. A phone with a browser is
enough. The release page below has the package and its SHA-256 checksum.

### 1. Download and check the package

SoundTap comes as one file for every model, `SoundTap-X.Y.Z.stu`. The speaker picks the
parts that belong to it. A [preview](#1-which-speaker-you-have) takes
`SoundTap-X.Y.Z-preview.stu` from the same release instead, with its own `.sha256`.

1. Open the [newest release](https://github.com/stein155/soundtap/releases) and
   download `SoundTap-X.Y.Z.stu` and `SoundTap-X.Y.Z.stu.sha256`.
2. Check that the download is complete and unchanged:

   ```sh
   sha256sum -c SoundTap-*.stu.sha256          # Linux
   shasum -a 256 -c SoundTap-*.stu.sha256      # macOS
   ```

   On Windows, `certutil -hashfile SoundTap-X.Y.Z.stu SHA256` prints the hash; compare it
   with the one in the `.sha256` file.

> [!NOTE]
> Take the release GitHub marks *Latest*. One marked *Pre-release* is an alpha: a test
> version, signed like a release, that has not passed the hardware test yet.

### 2. Put the speaker in setup mode

Bose's software opens its own Wi-Fi network in setup mode, with an upload page on port 17008.
No cable and no computer are needed: a phone with a browser will do.

1. On a SoundTouch 10 or 20, hold **Preset 2 + Volume −** until it opens its setup network
   (Bose's *AP mode*). On a Wireless Link, start setup mode as Bose's manual describes.
2. Join that network (named *Bose …*) with your phone or computer.
3. The speaker is the network's gateway: `192.168.1.1` on a SoundTouch 20 (its network is
   called *Bose SoundTouch Wi-Fi Network*), `192.0.2.1` on the other models.

### 3. Send the package

1. In a browser on that phone or computer, open the upload page: on a SoundTouch 20
   `http://192.168.1.1:17008/update.html`, on the other models
   `http://192.0.2.1:17008/update.html`. If it does not open, use the gateway address your
   phone or computer shows for that network.
2. Bose's update page shows an upload form. Choose `SoundTap-X.Y.Z.stu` and send it.

Uploading takes about two to three minutes; keep the page open until it answers.

A SoundTouch 20 that is already on your Wi-Fi under Bose's software has the same page at
`http://<speaker address>:17008/update.html`; then setup mode is not needed. On the other models,
use setup mode.

From a terminal the same upload is one command (on a SoundTouch 20 use `192.168.1.1` instead
of `192.0.2.1`):

```sh
curl -X POST -H 'Expect:' -F 'filename=@SoundTap-X.Y.Z.stu;type=application/octet-stream' http://192.0.2.1:17008/update.html
```

If it answers HTTP 500, do not send the package again straight away: wait until you are sure
the speaker is not still installing.

Then go on with [What happens next](#5-what-happens-next).

<details>
<summary>The same over a USB cable</summary>

If the setup network does not work for you, Bose's updater also listens on the speaker's USB
service port.

| Model | Port to use |
| --- | --- |
| SoundTouch 20 | the micro-USB port on the back labelled **SETUP A** (not the large USB-A port) |
| Wireless Link adapter | its micro-USB port |
| SoundTouch 10 | its micro-USB service port |

Bose's software opens the USB link only after a **cold start with nothing plugged in**, and
the speaker's chip prefers to boot from USB when a computer is attached at power-on. So:

1. **Unplug the USB cable** and **unplug the speaker's power**. Wait ten seconds.
2. **Plug the power back in** and wait about **one minute**, until the speaker has fully started.
3. **Now plug the USB cable** into the speaker and your computer.

The speaker appears as a new network adapter (*SoundTouch System* or *Bose SoundTouch System*).
It gives your computer the address `203.0.113.2` and is itself `203.0.113.1`.

- **macOS:** nothing to do; the adapter comes up by itself.
- **Linux:** the new `usb0`/`enx…` interface gets its address by DHCP. If it does not:
  `sudo ip addr add 203.0.113.2/30 dev <interface> && sudo ip link set <interface> up`.
- **Windows:** the adapter appears under *Network adapters* as *SoundTouch System*.

Check the link: `ping 203.0.113.1` should answer. Then send the package as above, to
`http://203.0.113.1:17008/update.html`.

</details>

## 5. What happens next

**Leave the speaker alone and keep it powered.** Whichever route you took, it takes about four
to six minutes to come back as SoundTap. A low progress number during the download is not a
reason to interrupt it. The number on Bose's update screen does not reach 100: the speaker
restarts by itself at about 87 percent.

It writes SoundTap next to Bose's software, restarts, and comes up as SoundTap. **Do not pull
the power while it is busy**, and do not send the package again. A SoundTouch 20 should show
SoundTap on its display a few seconds after it restarts, then updates its network chip
and restarts once more, so allow extra time; a SoundTouch 10 sweeps its lights from side to
side while it starts.
If it has not come back after ten minutes (twenty on a SoundTouch 20 or 30), keep it powered and see
[When something goes wrong](#when-something-goes-wrong).

The speaker can come back with a different IP address than it had under Bose's software; a
SoundTouch 20 often does, because its network chip is replaced. The install scripts look for it on your network by themselves. If you cannot find it, look for the
speaker's name in your router's list of devices, or open `http://soundtap.local`.

### Answer the question: SoundTouch 20 Series III and SoundTouch 30

SoundTap has [not been tested on these models yet](compatibility.md#not-tested-yet), so it stays on
trial until you approve it. Get the speaker on your network within the hour (below). Then play
something, open the speaker's page or the SoundTap app, and answer whether sound and network work.
Until you have answered it installs no update; the compatibility page says what happens without an
answer or without a network.

### Put the speaker on your Wi-Fi

<a id="4-put-the-speaker-on-your-wi-fi"></a>

After the install the speaker joins the Wi-Fi Bose's software was on. A SoundTouch 10 or Wireless Link takes over WPA, WEP or open
networks; a SoundTouch 20 joins 2.4 GHz networks that are open or use WEP, WPA or WPA2. Chosen on
its setup page, no speaker joins WPA3 (Bose's software did not either): a network that mixes WPA2 and
WPA3 is joined over WPA2, and one that is WPA3 only is not (the setup page says so). A
SoundTouch 20 also joins networks on channel 13 and networks that require protected management
frames. If the speaker does not show up on your network, use its setup network:

**SoundTouch 10 and Wireless Link.** A speaker without Wi-Fi settings opens its own network,
named after the speaker, for example **`SoundTap ST10 A1B2C3`** (`SoundTap-Setup` when
that name cannot be used). On a SoundTouch 10 the Wi-Fi light turns amber.

1. Join that network with your phone or laptop.
2. The setup page opens by itself. If it does not, browse to **http://192.168.42.1**.
3. Check the speaker's name and tap **Next**.
4. Pick your home network and type its password.

On a SoundTouch 10 the light blinks white while it connects and stays dimly white once it is on
your network. The setup network then disappears.

**SoundTouch 20.** The same as above. Bose's software keeps the network in a different
place on this model, and SoundTap reads it from there on its first start: the speaker comes up
on the cable or on the network Bose's software used, and about two minutes later restarts once
and joins your Wi-Fi by itself, as long as it is a 2.4 GHz network. If it cannot take over the
network, the speaker opens its setup network, and you choose your Wi-Fi there once more. Its
temporary setup network is open and named after the speaker, as on the SoundTouch 10. If it
does not show up or does not work, open an
[install or recovery issue](https://github.com/stein155/soundtap/issues/new?template=install.yml).

**What comes over from Bose's software.** The speaker keeps its name; one longer than the 63
bytes a SoundTap name holds is cut short at a whole character. Of the presets, only
radio stations (TuneIn and Radio Browser) come over. Presets for Spotify, other music services, or music from your computer or a media
server stay empty: store them again in SoundTap.

### Start playing

<a id="5-start-playing"></a>

Open **http://soundtap.local** on any phone, tablet or computer on the same network. Every
speaker also has its own address, `http://soundtap-<serial number>.local` with the serial
number in lower case (the MAC address on a speaker whose serial number cannot be read);
renaming the speaker does not change it. The app does not show that serial number, so the IP
address is often the easier way. Your router's list of devices shows it under the speaker's
name: a speaker called *Kitchen*, for example, appears as `kitchen` (the name Bose's
software gave it comes over). With more than one speaker, `soundtap.local` reaches one of them,
and the page it serves works the same for all of them. It opens on the speaker you used last in
that browser.

Add the page to your home screen and it behaves like an app; no app store needed. On a
computer you can also use the SoundTap app for macOS, Windows or Linux: on Windows get it from the
[Microsoft Store](https://apps.microsoft.com/detail/9p9xnv4phv3n) (easiest), on any of the three from the
[releases](https://github.com/stein155/soundtap/releases). It finds your speakers by itself. From
there:

- **Presets:** search a station, then hold a preset tile to save it. The buttons on the speaker
  play the same six presets. With more than one speaker, **Copy to other speakers** under the
  presets puts them on the others too, except a preset that plays from a media server.
- **Spotify:** the speaker appears in the Spotify app under *Devices*.
- **AirPlay:** it appears in the AirPlay menu of your iPhone, iPad or Mac.
- **MQTT:** *Settings → Integrations → MQTT*, enter your broker, and the speaker publishes its
  state and takes commands from any MQTT client. Topics are in the [FAQ](faq.md#mqtt).

## 6. Going back to Bose

<a id="going-back-to-bose"></a>

You need Bose's update file for your model, the one you saved
[before you started](#save-boses-update-file).

1. Open the speaker's *Settings → Connection and maintenance → Updates* page (the Android app
   sends you to the speaker's web page for a file).
2. Under *Other ways*, open *Back to Bose* and choose Bose's `Update.stu` on its own (it has no
   `.sig` file).
3. Choose *Install firmware* and confirm with *Yes, go back to Bose firmware*, then hold a button
   on the speaker (not volume) for two seconds when it asks; on a SoundTouch 300, switch the
   soundbar on, then hold a preset key on its remote for about three seconds. The speaker writes Bose's software and keeps running SoundTap until you restart it.
4. Choose *Reboot into the new firmware*, confirm with *Yes, reboot* and hold a button on the
   speaker once more.
5. Leave it powered while it restarts. It comes back with Bose's software.

What to know first:

- **It is not a factory reset.** Bose's software goes back on the speaker, including the part
  that starts it, but not every byte SoundTap wrote is removed. A file that contains any part
  of SoundTap is refused before anything is written.
- **SoundTouch 20:** this puts Bose's software back on the main processor. The separate
  network chip still runs SoundTap's app at first; Bose's software then puts its own app back
  there by itself when it finds another one. While it does, the speaker is off the network for
  about 12 minutes after it restarts. Leave it powered and wait; do not unplug it or start
  over. It then joins the Wi-Fi network Bose's software was on before SoundTap by itself. Set up
  Wi-Fi again in the Bose app only if your network changed since. It may come back without its
  presets.
- **SoundTouch 300:** the soundbar's own processor keeps the firmware it has, so this is not a
  full soundbar restore either.
- **With a USB stick, also when SoundTap does not start any more:** SoundTap's bootloader has
  a USB stick route built in, so this works only on a speaker that runs SoundTap: put a file
  on the stick named `Update.stu`, then hold
  **Volume − and Preset 4** (SoundTouch 10, 20) while powering on (the Wireless Link has no
  stick route: it goes back with the Updates page above or with SoundTap's recovery tool, see
  [Backing up over USB](usb-backup.md#writing-a-backup-back)). A SoundTap release's `.stu` puts SoundTap back, any version of it. Bose's own
  update file for your model puts Bose's software back, its bootloader included; on a
  SoundTouch 20 Bose's software then updates the network module itself. Holding the keys is the
  permission, so no `.sig` is needed. Once Bose's software is back, the bootloader is Bose's
  again: its stick route takes only Bose's own file and refuses a SoundTap file. To install
  SoundTap again from there, use [step 3](#3-install-automatically) or
  [step 4](#4-without-internet-upload-the-file). The SoundTouch 300 starts the stick from its remote
  ([USB stick](#usb-stick)).
- **When the speaker does not start at all:** SoundTap's recovery tool `soundtap-recovery` puts
  SoundTap or Bose's software back over USB from a computer, on all four models; on a SoundTouch
  20 that means opening the speaker to hold its BUSY pad. See
  [Backing up over USB](usb-backup.md#writing-a-backup-back).

If you are stuck, open an
[install or recovery issue](https://github.com/stein155/soundtap/issues/new?template=install.yml)
with exactly what you did.

## Updating

SoundTap updates as one system from the speaker's *Settings → Connection and maintenance →
Updates* page:

- **SoundTap** (`SoundTap-X.Y.Z.stu`): the whole system. It is written into the *other*
  half of the speaker's storage while the current one keeps running. The new version has to
  stay up for a minute before the speaker keeps it (a SoundTouch 20 also waits until its
  network chip runs SoundTap's app, longer when that app is new); if it does not, the
  speaker goes back to the previous version after a few restarts. The check does not need your
  network.

When a newer SoundTap release is out, the Updates page says so and shows what is new. Tap
*Update* and confirm once: the speaker downloads the signed release itself, with no button
on the speaker, writes it into the other half and restarts into it by itself. A page over the
app follows it until it is back. This takes several minutes; keep the speaker plugged in. You
can close that page and go on using the app, your other speakers too; a notice above the player
shows how far the update is, and a tap on it opens the page again; it goes once the update is
done. If the install fails, the
speaker does not restart and keeps running what it had.

To install a file you downloaded, or to go back to an older version, upload it instead, under
*Other ways* → *Upload a file* (the Android app sends you to the speaker's web page for this).
Every upload waits for you to hold a button on the speaker, with or without its signature.
Every release file comes with a signature (`.sig`): select both together, and the speaker checks
it; a `.sig` that does not match the file or the SoundTap release key is refused. A file
without one, such as your own build, installs too: the page says it is not signed. After the
upload, *Reboot into the new firmware* starts it, with one more hold on the speaker.

<details>
<summary>The same from the command line</summary>

Use the speaker's own address, never the shared `soundtap.local`, so the update reaches the
speaker you mean:

```sh
SPEAKER=<the speaker's IP address>
curl --fail -X POST --data-binary @SoundTap-1.0.0.stu \
     -H 'Content-Type: application/octet-stream' \
     -H 'X-SoundTap-Confirm: install' \
     -H "X-SoundTap-Signature: $(cat SoundTap-1.0.0.stu.sig)" \
     "http://$SPEAKER/api/firmware?install=1" && \
curl --fail -X POST -d '{"confirm":true}' "http://$SPEAKER/api/reboot"
```

Both requests wait for a button held on the speaker. The reboot runs only if the install
request succeeds. If the request fails or is interrupted,
find out why before you retry or reboot. The install answer names the slot it wrote and the one
still running. The package holds everything
the speaker needs: bootloaders that differ from it are written too, and ones that match are
not touched ([ADR 0008](../decisions/0008-one-universal-stu.md)).

</details>

## Buttons that always work

On the SoundTouch 10 and 20 these work without network and without the web page. Hold both
buttons for **ten seconds**:

| Hold | What happens |
| --- | --- |
| **Preset 1 + Volume −** | Factory reset: presets, settings, the name, paired devices and Wi-Fi are cleared and the setup network comes back. |
| **Preset 2 + Volume −** | Setup mode: opens the setup network so you can move the speaker to another network. It keeps the saved one: hold again, restart the speaker, or leave the setup network unused for 5 minutes to go back. |
| **Preset 4 + Volume −** | Update: checks for a newer SoundTap release and installs it, as **Update** on the Updates page does. With no newer release or no internet nothing happens; a speaker with a display says so. |

Letting go early cancels. The reset and setup gestures clear user state or change setup mode;
they do not replace firmware. Held while the speaker powers on, Preset 4 + Volume − is the USB
stick recovery instead (below). A factory reset also clears the speaker's logs. It leaves the settings
Bose's software kept on the speaker, for the way back to Bose; Bose's own factory reset clears
those once Bose's software is back. They are not available from the remote. On the Wireless Link, hold
**both buttons for ten seconds** to enter or leave setup mode. Bluetooth pairing is separate
([FAQ](faq.md#bluetooth-and-aux)).

## SoundTouch 300

The SoundTouch 300 takes the same package as the other models and installs the same way.

- After the install the bar takes over the Wi-Fi Bose's software was on. If it opens its own
  setup network (`SoundTap ST300 …`) instead, connect it again from there.
- The soundbar's own processor and its firmware are never touched. The bass module, rear
  speakers, HDMI, ADAPTiQ and the remote keep their pairing and settings. The bar has no
  buttons: SoundTap is controlled from the app and the bar's remote.
- When SoundTap starts playing it asks the bar to switch to its input. Starting something on
  the TV while SoundTap plays does not switch back by itself: pick TV in the app or on the remote.
- If the bar does not come back after an install or update, keep it powered and open an
  [install or recovery issue](https://github.com/stein155/soundtap/issues/new?template=install.yml)
  with what you did and how long it has been, before you try anything else.

## USB stick

<a id="route-3-usb-stick"></a>
<a id="fallback-usb-stick"></a>

The stick route is SoundTap's own: it is built into SoundTap's bootloader, so it works only on
a speaker that already runs SoundTap. There it puts a SoundTap release or Bose's own file on the
speaker, also when SoundTap does not start any more
([Going back to Bose](#going-back-to-bose)).

A speaker that still runs Bose's software has Bose's bootloader. Its stick route takes only
Bose's own update file for that model: a SoundTap file on the stick is refused, and the speaker
starts Bose unchanged. To install SoundTap from Bose, use
[step 3](#3-install-automatically) or [step 4](#4-without-internet-upload-the-file).

On a SoundTouch 10 or 20 that runs SoundTap:

1. Put the package on a FAT USB stick, named `Update.stu`. No `.sig` is needed: SoundTap's stick
   route does not ask for one (see [Going back to Bose](#going-back-to-bose)).
2. Plug the stick into the micro-B port through an OTG adapter.
3. Hold **Volume − and Preset 4** while powering on.

SoundTap's bootloader then installs the package and starts it. On a SoundTouch 10 the Wi-Fi light
blinks slowly while it writes, then stays on; three slow blinks mean the file was refused, ten
fast blinks that the install failed. A SoundTouch 20 shows its progress and the result on its
display. The Wireless Link has no stick gesture: it recovers over ROM USB with
[`soundtap-recovery`](usb-backup.md).

On a SoundTouch 300 that runs SoundTap the stick starts from the remote, as Bose's own USB
update does: put the stick in the bar's USB port and unplug the bar. Press **SoundTouch** on the
remote once, then hold **CC** alone while the power comes back, until the lights move (about five
seconds); SoundTouch and CC held together start the bar as usual. The Wi-Fi light blinks slowly
while the stick writes, and the bar starts on the package after about three and a half minutes,
its Wi-Fi, presets and pairings kept. With Bose's update file for the bar it goes back to Bose; with a
SoundTap release it puts SoundTap back. On Bose's software the stick does not install SoundTap
on the bar either. If writing its bootloader fails, the way back is ROM USB with
`soundtap-recovery`; make a backup first.

## When something goes wrong

| What you see | What to do |
| --- | --- |
| `curl` answers `500` | Sometimes a first attempt is refused, but it can be a real failure. Make sure no install is running before you try again. |
| `curl` cannot connect at all | Check you are on the speaker's setup network and use its gateway address. Over USB: the link is only offered after a cold start with no USB attached. |
| No new network adapter appears (USB) | Use a data cable, not a charge-only one. Power first, USB after one minute. |
| The speaker does not come back after installing | Keep it powered: it may still be writing, and a SoundTouch 20 also updates its network chip. Note the model, the route, how long it has been and the last answer you saw, and open an [install or recovery issue](https://github.com/stein155/soundtap/issues/new?template=install.yml). |
| The speaker's network does not show up | On a SoundTouch 10, hold **Preset 2 + Volume −** for ten seconds. |
| The setup page does not open | Browse to `http://192.168.42.1` yourself. |
| `soundtap.local` does not open | Use the IP address from your router. Some Android phones do not resolve `.local` names. |
| An update is refused | Select the `.sig` file together with the package, or pick the `.stu` alone and hold a button on the speaker when it asks. |
| Anything else | *Settings → Connection and maintenance → Help and support → Support bundle* downloads the diagnostics; attach it to an [issue](https://github.com/stein155/soundtap/issues/new). |

## Where to read next

The [FAQ](faq.md) answers the everyday questions, [what works on which model](features.md) says
what SoundTap does on each model, and the [runbook](../../RUNBOOK.md) covers teaching a remote, Apple Home
and Snapcast clients.
