# Installing ReadyShelf

The reader is included: there is nothing else to install. You need the internet
once, to download your library.

## Download
Open the [Releases page](https://github.com/zamays/readyshelf/releases). Under
the newest version, open **Assets** and choose the file for your computer:

| Your computer | File name ends with |
|---|---|
| Windows | `-windows-setup.exe` |
| Mac with an M1 chip or newer | `-mac-apple.dmg` |
| Mac with an Intel chip | `-mac-intel.dmg` |
| Linux PC | `_amd64.deb` |
| Raspberry Pi, 64-bit | `_arm64.deb` |
| Raspberry Pi, 32-bit | `_armhf.deb` |

You do not need the "Source code" or `reader-source` files.

The installers are **not signed** yet, so Windows and macOS warn you about them.
Only use files from that page.

## Windows
1. Run `readyshelf-…-windows-setup.exe`. If Windows says it protected your PC,
   choose **More info**, then **Run anyway**.
2. Open **ReadyShelf** from the desktop or Start menu. It opens in your web
   browser, and an icon beside the clock shows that it is running. Windows may
   keep the icon behind the **^** arrow: drag it out to see it all the time.
   Before Windows 11 24H2, a black window shows for a moment at the start.

## Mac
1. Open the `.dmg` you downloaded and drag ReadyShelf onto Applications.
2. Open it. macOS will refuse the first time: go to **System Settings →
   Privacy & Security** and choose **Open Anyway**.

It opens in your web browser, and an icon of books in the menu bar, at the top
of the screen, shows that it is running.

## Linux and Raspberry Pi
In the folder with the `.deb` you downloaded, run this, using its file name:

    sudo apt install ./readyshelf_…_arm64.deb

Open **ReadyShelf** from the menu, or type `readyshelf`. Other systems can
unpack the `.tar.gz` and run `./readyshelf`.

To start it with the Pi and share the library on your home network:

    sudo systemctl enable --now readyshelf@$USER

See [readyshelf.service](../packaging/readyshelf.service) for using an external
drive, and the [README](../README.md#raspberry-pi) for managing it from a phone.

## Upgrading
From version 0.5.0, ReadyShelf can also update itself: see
[Update now](GUIDE.md#update-now). To do it by hand:

1. **Close ReadyShelf first**, with **Close ReadyShelf** on its home page or
   **Quit ReadyShelf** from its icon. If the
   old one is still running, the new one cannot open and tells you to close it.
2. Download the new version and install it the same way as the first time. On a
   Mac, choose **Replace** when asked.

   Windows and macOS warn you again for each new version, because the installers
   are not signed. On a Mac, open it, then go to **System Settings → Privacy &
   Security** and choose **Open Anyway**. On Windows, choose **More info**, then
   **Run anyway**.
3. Open it. The version is shown at the top of the page.

Your downloads and settings are kept. If you started it with the Pi, run
`sudo systemctl restart readyshelf@$USER` after installing.

## Closing and removing
Press **Close ReadyShelf** at the top of its pages. On Windows and Mac, you can
also choose **Quit ReadyShelf** from its icon, even with no page open. Closing
the browser tab alone leaves it running, so that downloads can finish. Removing
the program does not remove your downloads.

### Remove the program
- **Windows:** uninstall ReadyShelf in **Settings → Apps**.
- **Mac:** drag ReadyShelf from Applications to the Trash.
- **Linux and Raspberry Pi:** run `sudo apt remove readyshelf`. If you set it to
  start with the computer, first run
  `sudo systemctl disable --now readyshelf@$USER`.
- **Unpacked `.tar.gz`:** delete the folder you unpacked.

If you used **Update now** on a Mac, the version before is kept as a hidden item
in Applications, `.ReadyShelf-previous`. Press Command-Shift-period in the
Applications folder to see it, or use the script below, which removes it.

### Delete your downloads
This step is optional. Downloads are in the `ReadyShelf` folder in your home
folder (your user folder on Windows).

**Your household plan is in that folder too.** If you have filled it in, copy
`household-plan.html` somewhere else before you delete the folder. Do the same
with your own PDFs in its `manuals` folder.

If you saved downloads to another drive or a folder you chose, delete them there
as well.

### Or use the script (Mac and Linux)
[uninstall.sh](../scripts/uninstall.sh) can do both steps. Download it, then in
the folder it is in, run:

    bash uninstall.sh

It lists what it found and asks before removing anything, then asks separately
whether to delete your downloads, including those on connected drives. It keeps
your household plan and your own manuals. Run `bash uninstall.sh --help` for the options.

## First test
Add a small item (Wikipedia `cr`, without images). Turn Wi-Fi off, close
ReadyShelf, open it again and check you can still read it.
