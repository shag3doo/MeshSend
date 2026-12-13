<p align="center">
  <img src="https://raw.githubusercontent.com/shag3doo/MeshSend/main/docs/social-preview.png" alt="MeshSend Banner" width="760" />
</p>

# <img src="https://raw.githubusercontent.com/shag3doo/MeshSend/main/docs/meshsend-icon.png" width="32" align="absmiddle" alt="MeshSend Icon" /> Welcome to MeshSend

**Fast, private file and text sharing across all your devices — no account, no cloud, no file-size limits.**

Whether your devices are sitting on the same Wi-Fi, connected over your personal Tailscale network, or miles apart with a friend who has never heard of Tailscale, **MeshSend** automatically finds the fastest direct path and sends your files or text in one click.

---

## Why MeshSend?

- **Instant on Wi-Fi** — Automatically discovers your Mac, Windows, and Linux devices on the same network for full local-network transfer speeds.
- **Works Across the Internet** — Seamlessly switches to Tailscale or a one-time QR code / link when devices aren't on the same Wi-Fi.
- **Send Text & Snippets Too** — Share links, notes, or clipboard text directly and copy them with one click on the receiving device.
- **Private by Design** — Your files go straight from device to device with end-to-end encryption. Nothing is ever uploaded to a cloud server.
- **Public Wi-Fi Ready** — Turn on an optional **Receiver PIN** in Settings so strangers on café or hotel Wi-Fi can't send files to you.
- **100% Free & Open Source** — Licensed under GNU GPLv3, with zero ads and zero tracking.

---

## Download MeshSend

Grab the latest installer from the **[Releases Page](https://github.com/shag3doo/MeshSend/releases/latest)**:

| Platform | What to Download | How to Install |
| :--- | :--- | :--- |
| **Windows** | `MeshSend-Setup-x.y.z-x64.exe` | Double-click to install (includes the app, right-click menu, and CLI) |
| **macOS (Apple Silicon)** | `MeshSend-x.y.z-macOS-arm64.dmg` | Open the `.dmg` and drag **MeshSend** into **Applications** |
| **Linux** | `MeshSend-x.y.z-linux-x86_64.AppImage` | Make executable (`chmod +x`) and double-click — works on Ubuntu, Fedora, Arch, Mint, SteamOS, and more |

---

## Getting Started in 30 Seconds

1. **Open MeshSend** on both devices. They'll automatically appear in each other's device list.
2. **Select one or more devices** (you can send to multiple devices at once!).
3. **Click _Send Files_ or _Send Text_**:
   - **Files** save straight to your **Downloads** folder (changeable anytime in **Settings**) with a one-click **Show in Folder** shortcut.
   - **Text** appears right in the **Received Text** card with a one-click **Copy** button.

### Sharing with someone not on your Wi-Fi?
Tap the **QR icon** in the top bar:
- Show **My QR** (or copy your `meshsend://tc...` link) so they can connect from anywhere — no account required.
- Or switch to **Scan / Paste** to add their link or IP address.

---

## Frequently Asked Questions

**Do my files pass through any server?**
No. On Wi-Fi and direct connections, files travel directly between your devices. Everything is encrypted end-to-end.

**Can I change where received files are saved?**
Yes — click the **folder icon** or **Settings (⚙)** in the top bar to pick any folder. By default, MeshSend uses your computer's **Downloads** folder.

**How do I stop strangers on public Wi-Fi from sending me files?**
Open **Settings (⚙)** and set a **Receiver PIN**. Anyone sending to you will be asked for that PIN first, and repeated wrong guesses are automatically locked out.

**Will incoming files overwrite my existing downloads?**
Never — if a file with the same name already exists in your Downloads folder, MeshSend automatically saves the new file as `filename (1).ext` so nothing is lost.

**Is my remote QR link safe on public Wi-Fi?**
Yes — your remote `meshsend://tc...` link is never broadcast over Wi-Fi. It is only shared when you explicitly show your QR code or copy the link.

**Why does Windows or macOS show a security warning on first launch?**
MeshSend is an independent open-source project and is currently in the process of obtaining code-signing certificates. On Windows, click **More info → Run anyway**; on macOS, right-click the app and choose **Open**.

---

## Support MeshSend

MeshSend is completely free and open source under the **GNU GPLv3** license. If it saves you time, you can support ongoing development with a coffee:

- **[buymeacoffee.com/karlbasaong](https://buymeacoffee.com/karlbasaong)**

<a href="https://buymeacoffee.com/karlbasaong">
  <img src="https://raw.githubusercontent.com/shag3doo/MeshSend/main/docs/buymeacoffee-qr.png" width="180" alt="Buy Me a Coffee QR Code" />
</a>
