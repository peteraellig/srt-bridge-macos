# <img src="docs/srt-bridge-icon.png" width="48" height="48" alt=""> <img src="docs/srt-sender-icon.png" width="48" height="48" alt=""> <img src="docs/srt-receiver-icon.png" width="48" height="48" alt=""> SRT Bridge - Sender - Receiver for macOS

Visit the [fastvideo SRT website](https://fastvideo.ch/srt.html) for an overview of the package.  

The fastvideo SRT package includes three applications. The bridge routes streams between the two endpoints. Each application has its own download.  
Works up to UHD (1 channel tested) 16ch-Audio-support.  

- [fastvideo SRT Sender](https://github.com/peteraellig/fastvideo-srt-sender) sends up to four SDI feeds from the venue and receives one return feed.
- [fastvideo SRT bridge](https://github.com/peteraellig/srt-bridge/releases/latest) connects senders and receivers and lets you route inputs to outputs in the matrix.
- [fastvideo SRT Receiver](https://github.com/peteraellig/fastvideo-srt-receiver) decodes up to four incoming streams and can send one return feed to the venue.


## Send, route and receive live video over SRT with the fastvideo macOS applications.  

| Application | Version | Purpose | Mac download | Windows documentation |
| --- | --- | --- | --- | --- |
| SRT Sender | 1.0.16 | Encode and send video over SRT. | [DMG](https://github.com/peteraellig/srt-bridge-macos/releases/download/v1.0.16-macos/fastvideo-SRT-sender-1.0.16-macOS.dmg) | [Sender README](https://github.com/peteraellig/fastvideo-srt-sender/blob/main/README.md) |
| SRT Bridge | 1.0.16 | Connect senders and receivers and route streams in the matrix. | [DMG](https://github.com/peteraellig/srt-bridge-macos/releases/download/v1.0.16-macos/SRT-Bridge-1.0.16-macOS.dmg) | [Bridge README](https://github.com/peteraellig/srt-bridge/blob/main/README.md) |
| SRT Receiver | 1.0.17 | Receive and decode incoming SRT streams. | [DMG](https://github.com/peteraellig/srt-bridge-macos/releases/download/v1.0.17-macos/fastvideo-SRT-receiver-1.0.17-macOS.dmg) | [Receiver README](https://github.com/peteraellig/fastvideo-srt-receiver/blob/main/README.md) |

[Receiver 1.0.17 release notes and SHA-256](https://github.com/peteraellig/srt-bridge-macos/releases/tag/v1.0.17-macos) · [Sender and Bridge 1.0.16 release notes and SHA-256](https://github.com/peteraellig/srt-bridge-macos/releases/tag/v1.0.16-macos)

Open the required DMG, drag the app into **Applications** and launch it from there. The linked Windows READMEs explain the SRT workflow and configuration. Installation steps and available features can differ on macOS. See **Help** in each app for its controls.

Both endpoints connect to the bridge as SRT callers. For internet connections, the bridge needs a publicly reachable UDP port. Its default SRT port is **21101/UDP**. Start with a test on your local network.

## Use a phone as a tally light

1. In Receiver, select the tally source and enable **ETH box, phone** in the **Tally** panel.
2. Scan the QR code in the **Tally** window and open the link in the phone’s browser.
3. Choose the camera. No app is required.

Phone and ETH box tally work independently of SRT Bridge. To send tally to Sender at the same time, enable **Sender** in the same panel. That connection uses the Bridge data channel.

## Receiver 1.0.17

- Receiver connects directly to the tally server over outbound TCP port 443. An ETH box can drive tally displays at the venue without a computer.
- Close FastVideo Tally and select **Take over from FastVideo Tally** to import your ETH boxes and phone code.
- Select **Digital inputs** to use contacts on an ETH box connected to your Mac by USB.
- Tally to Sender still uses the Bridge data channel. You can enable both routes independently.
- Receiver requests missing ATEM packets again to prevent stale tally indications. The tally matrix now shows vMix input names.

[Sender and Bridge 1.0.16 for macOS](https://github.com/peteraellig/srt-bridge-macos/releases/tag/v1.0.16-macos) remain compatible and do not need an update.

## Changes in 1.0.16

- All three apps now check for updates at startup and daily. You choose when to install.
- Sender and Receiver improve audio sync and stability during long sessions.
- Bridge Output now requests a keyframe when joining a running stream and uses less processing power when idle.

## Distribution and licenses

This repository provides macOS application downloads and documentation without application source code. GitHub's automatic source archives contain the repository files. Install the apps using the DMG downloads above.

Copyright © 2026 Peter Aellig. See the repository's [0BSD license](LICENSE) and the notices included with each app. Third-party components retain their own licenses. SRT Bridge includes notices in `Contents/Resources/licenses`, accessible through Finder's **Show Package Contents**.

AAC audio processing in all three applications uses Apple's AudioToolbox. 

Third-party source downloads include [Haivision libsrt 1.5.7 (MPL 2.0)](https://github.com/Haivision/srt/archive/refs/tags/v1.5.7.zip).
