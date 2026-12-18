# <img src="docs/logo.png" width="80" alt=""> fastvideo SRT Bridge for macOS · 0.62 Beta

**Send live video over the internet without changing the internet setup at either end.** With fastvideo SRT Bridge, neither the sender nor the receiver needs a fixed IP address or port forwarding. Both can use their existing internet connection, even a mobile hotspot with enough bandwidth.

**[Download for Mac (DMG, 40.3 MB)](https://github.com/peteraellig/srt-bridge-macos/releases/download/v0.6.2-beta/SRT-Bridge-0.6.2-macOS.dmg)** · [Release notes and SHA-256](https://github.com/peteraellig/srt-bridge-macos/releases/tag/v0.6.2-beta) · [Windows version](https://github.com/peteraellig/srt-bridge)

Requires **macOS 13 Ventura or later**  (Apple silicon only). The app is notarized by Apple. Finder and the disk image show the version as **0.6.2**.

![SRT Bridge for macOS showing four live SRT inputs and their video, audio and network statistics](docs/bridge.png)

Both the sender and the receiver initiate an outgoing SRT connection to the bridge as caller. Only the bridge needs a UDP port reachable from the internet. The bridge acts for both side as listener. SRT streams pass through without re-encoding.  

For a more detailed description, refer to the Windows version.

![An encoder and a decoder both call the bridge on UDP port 21101.](docs/how-srt-bridge-works.png)

## What we tested

We tested **four HD sources, one 4K source**, including the Output module with **SDI, OMT and NDI**. Capacity depends on your Mac, the video formats and the available bandwidth.  
If you use the Bridge solely as a Bridge, without the output module enabled, it should be able to handle up to 8 UHD sources, depending on your internet connection and your Mac.  

## Connect your first stream

1. Open the DMG, drag **SRT Bridge** into **Applications**, then launch it from there. Allow local network access when prompted.
2. Start on your local network. In **Setup**, check the SRT port (default **21101/UDP**). Allow incoming connections to the app.
3. Set the sender to **Caller** and use the Mac’s local IP address, the SRT port and the sender stream ID. Check that the channel shows **LIVE**.
4. Open **Links** on the channel, copy the forward receiver URL to your decoder and set it to **Caller**. Use **Matrix** to route the input to the receiver.
5. For connections over the internet, use the bridge’s public address. If the Mac is behind a router, forward the configured SRT UDP port to the Mac.

For local output, choose **OMT** or **NDI** to publish on the network, or **SDI** for a physical video output. NDI needs the NDI runtime. SDI needs compatible Blackmagic Design hardware and Desktop Video drivers. You still need to grant driver permissions for the BM Desktop drivers separately in the OS. As soon as you see the SDI card in BM's Desktop Video app, the bridge will recognize it as well.  

See **Help** in the app for stream IDs and remote access. Visit the [fastvideo SRT website](https://fastvideo.ch/srt.html) for the sender and receiver workflow.

## Distribution and licenses

This repository distributes the macOS app through GitHub Releases. It contains documentation and no application source code. GitHub’s automatic source archives contain only the repository files. Use the DMG to install the app.

Copyright © 2026 Peter Aellig. The app includes the [0BSD license](LICENSE). Third-party components retain their own licenses. In Finder, choose **Show Package Contents** on SRT Bridge and open `Contents/Resources/licenses` for the notices.

Third-party source downloads include [Haivision libsrt 1.5.7 (MPL 2.0)](https://github.com/Haivision/srt/archive/refs/tags/v1.5.7.zip) and [Fraunhofer FDK AAC 2.0.3 (complete upstream source)](https://github.com/mstorsjo/fdk-aac/archive/refs/tags/v2.0.3.zip).
