This directory is the build-time asset root for the packaged keel binary.

`scripts/package-self-contained.sh` (and the release workflow) fills it (not
committed):
  web.tar.gz      packaged NSH web client, compressed as one embedded payload
  client.tar.gz   NSH macOS .app payload, gzip tar of the native client
  client.zip      NSH Windows app directory (Keel.exe + bundle), ZIP
  icon.png        app icon
  README.md       release README

The full variant additionally embeds cmd/keel/pgassets/pg.txz (PostgreSQL 18
runtime tree, xz-compressed tar). That directory is separate so no thin or lite
build can accidentally carry it.

A repository build with only this file has no bundled runtime: `keel start`
falls back to an external PostgreSQL and web/dist, with a readable message.
