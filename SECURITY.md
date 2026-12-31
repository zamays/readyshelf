# Security

To report a security problem, use **Report a vulnerability** on the
[Security tab](https://github.com/zamays/readyshelf/security) of this
repository. Please do not open a public issue for it.

Only the latest version is fixed.

## What ReadyShelf protects, and what it does not
- Downloads use HTTPS and are checked against the checksum Kiwix publishes.
- Only this computer can change the library, unless you set a password. Other
  devices can change only how pages look on that device.
- Downloaded content is served separately, so it cannot change your library.
- PDFs are read for searching by a separate process, with limits on time and
  memory. What it finds is only ever shown as plain text.
- Anyone who uses the computer running ReadyShelf can manage it.
- `--lan` is not encrypted. Use it only on a network you trust.
- The installers are not signed.
