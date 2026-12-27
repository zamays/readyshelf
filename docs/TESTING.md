# Manual tests

Automated tests cover the logic on Linux, Windows and macOS, and the live test
(`scripts/smoke.sh`) runs the real reader on those systems. These need a person.

## Any computer
Follow [INSTALL.md](INSTALL.md) with an installer. Also: interrupt a download
with Stop and continue it, "Check files for damage", remove an item, and print
the household plan. Note exactly what Windows or macOS warned about.

## Raspberry Pi
Use a 64-bit system (Raspberry Pi OS Bookworm or newer) and an external drive
formatted as ext4 or exFAT.

1. Install the `arm64` `.deb`: `sudo apt install ./readyshelf_…_arm64.deb`
2. Mount the drive at `/mnt/library`, make your user its owner, then run
   `readyshelf --dir /mnt/library setup` (include a small map) and
   `readyshelf --dir /mnt/library password`.
3. `sudo systemctl edit readyshelf@$USER` and add the drive lines shown in
   [the service file](../packaging/readyshelf.service), then
   `sudo systemctl enable --now readyshelf@$USER`. Reboot.
   `systemctl status readyshelf@$USER` shows running.
4. On a phone on the same network, open `http://<pi-address>:8090/`. Open an
   article and move around the map. Sign in, add a small item, then remove it.
5. From the phone, add iFixit, then unplug the Pi. After restarting, sign in
   again and press Continue. When done, press "Check files for damage".
6. Disconnect the router from the internet and repeat step 4.

Report: Pi model, system version, drive type, the step and the exact message.
