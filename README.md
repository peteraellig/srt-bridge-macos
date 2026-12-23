# <img src="docs/logo.png" width="64" alt=""> SRT Bridge - Sender - Receiver for macOS

Visit the [fastvideo SRT website](https://fastvideo.ch/srt.html) for an overview of the package.

The fastvideo SRT package includes three applications. The bridge routes streams between the two endpoints. Each application has its own download.

- [fastvideo SRT Sender](https://github.com/peteraellig/fastvideo-srt-sender) sends up to four SDI feeds from the venue and receives one return feed.
- [fastvideo SRT bridge](https://github.com/peteraellig/srt-bridge/releases/latest) connects senders and receivers and lets you route inputs to outputs in the matrix.
- [fastvideo SRT Receiver](https://github.com/peteraellig/fastvideo-srt-receiver) decodes up to four incoming streams and can send one return feed to the venue.


## Send, route and receive live video over SRT with the fastvideo macOS applications.  

| Application | Version | Purpose | Mac download | Windows documentation |
| --- | --- | --- | --- | --- |
| SRT Sender | 0.2.14 | Encode and send video over SRT. | [DMG](https://github.com/peteraellig/srt-bridge-macos/releases/download/v0.7.01-macos/fastvideo-SRT-sender-0.2.14-macOS.dmg) | [Sender README](https://github.com/peteraellig/fastvideo-srt-sender/blob/main/README.md) |
| SRT Bridge | 0.7.01 | Connect senders and receivers and route streams in the matrix. | [DMG](https://github.com/peteraellig/srt-bridge-macos/releases/download/v0.7.01-macos/SRT-Bridge-0.7.01-macOS.dmg) | [Bridge README](https://github.com/peteraellig/srt-bridge/blob/main/README.md) |
| SRT Receiver | 0.2.14 | Receive and decode incoming SRT streams. | [DMG](https://github.com/peteraellig/srt-bridge-macos/releases/download/v0.7.01-macos/fastvideo-SRT-receiver-0.2.14-macOS.dmg) | [Receiver README](https://github.com/peteraellig/fastvideo-srt-receiver/blob/main/README.md) |

[Release details and SHA-256 checksums](https://github.com/peteraellig/srt-bridge-macos/releases/tag/v0.7.01-macos)

Open the required DMG, drag the app into **Applications** and launch it from there. The linked Windows READMEs explain the SRT workflow and configuration. Installation steps and available features can differ on macOS. See **Help** in each app for its controls.

Both endpoints connect to the bridge as SRT callers. For internet connections, the bridge needs a publicly reachable UDP port. Its default SRT port is **21101/UDP**. Start with a test on your local network.

## Distribution and licenses

This repository provides macOS application downloads and documentation without application source code. GitHub's automatic source archives contain the repository files. Install the apps using the DMG downloads above.

Copyright © 2026 Peter Aellig. See the repository's [0BSD license](LICENSE) and the notices included with each app. Third-party components retain their own licenses. SRT Bridge includes notices in `Contents/Resources/licenses`, accessible through Finder's **Show Package Contents**.

Third-party source downloads include [Haivision libsrt 1.5.7 (MPL 2.0)](https://github.com/Haivision/srt/archive/refs/tags/v1.5.7.zip) and [Fraunhofer FDK AAC 2.0.3](https://github.com/mstorsjo/fdk-aac/archive/refs/tags/v2.0.3.zip).

<p align="center">
  <img src="docs/srt-bridge-icon.png" width="96" height="96" alt="SRT Bridge"> &nbsp;
  <img src="docs/srt-sender-icon.png" width="96" height="96" alt="SRT Sender"> &nbsp;
  <img src="docs/srt-receiver-icon.png" width="96" height="96" alt="SRT Receiver">
</p>
