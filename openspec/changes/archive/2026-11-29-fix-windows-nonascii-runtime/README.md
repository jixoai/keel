# fix-windows-nonascii-runtime

v0.6.1 still fails when KEEL_HOME contains Chinese characters because the embedded PostgreSQL runtime is extracted under that non-ASCII path; initdb's postgres child receives GBK path bytes. Extract the runtime cache to an ASCII path on Windows when KEEL_HOME is non-ASCII, keep the data under KEEL_HOME, add a Windows unit test, and release v0.6.2 without touching v0.6.1.
