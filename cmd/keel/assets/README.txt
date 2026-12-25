This directory is the build-time asset root for the single keel binary.

The release workflow fills it (not committed):
  web.tar.gz      packaged NSH web client, compressed as one embedded payload
  client.tar.gz   NSH macOS .app payload, gzip tar of the native client
  client.zip      NSH Windows app directory (Keel.exe + bundle), ZIP
  icon.png        app icon
  README.md       release README

There is no PostgreSQL runtime asset. A repository build with only this file
has no bundled runtime: `keel start` falls back to web/dist and the local
SQLite mount under $KEEL_HOME.
