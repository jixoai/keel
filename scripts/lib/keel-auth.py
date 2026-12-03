#!/usr/bin/env python3
"""Authenticate an E2E script against a fresh `keel serve`.

The product uses account login plus a header bearer (no CSRF). Shell E2E
scripts need the bearer for raw `curl` calls; this helper produces it without
ever writing a password or a setup token to stdout:

  * `bootstrap` reads a one-time setup token from a 0600 file, sets the first
    super admin's username/password, logs in, and changes the password once
    (the bootstrap path always forces a change).
  * `login` authenticates an existing account.

Output is one JSON line naming the jar and CSRF files. Errors are the server's
own refusal text; no credential is echoed. Passwords arrive through the
environment (`KEEL_ACCOUNT_PASSWORD`, `KEEL_ACCOUNT_NEW_PASSWORD`) so they do
not appear in `ps` or in shell history.

Usage:
  KEEL_ACCOUNT_PASSWORD=… KEEL_ACCOUNT_NEW_PASSWORD=… \
    python3 scripts/lib/keel-auth.py bootstrap \
      --base http://127.0.0.1:13682 \
      --token-file /tmp/setup.token \
      --username e2e-admin \
      --jar /tmp/cookies.txt \
      --csrf-file /tmp/csrf.txt

  KEEL_ACCOUNT_PASSWORD=… \
    python3 scripts/lib/keel-auth.py login \
      --base http://127.0.0.1:13682 \
      --username e2e-admin \
      --jar /tmp/cookies.txt \
      --csrf-file /tmp/csrf.txt
"""

from __future__ import annotations

import argparse
import json
import os
import stat
import sys
import urllib.error
import urllib.request

AUTH_HEADER = "Authorization"


class Failure(RuntimeError):
    pass


class Client:
    def __init__(self, base: str):
        self.base = base.rstrip("/")
        self.token = ""
        self.account_id = ""

    def _request(self, method: str, path: str, body: dict | None = None) -> dict:
        raw = None
        headers = {}
        if body is not None:
            raw = json.dumps(body).encode("utf-8")
            headers["Content-Type"] = "application/json"
        if self.token:
            headers[AUTH_HEADER] = "Bearer " + self.token
        request = urllib.request.Request(
            self.base + path, data=raw, headers=headers, method=method
        )
        try:
            with urllib.request.urlopen(request, timeout=20) as response:
                payload = response.read()
        except urllib.error.HTTPError as err:
            payload = err.read()
            detail = payload.decode("utf-8", "replace")
            raise Failure(
                f"{method} {path}: HTTP {err.code}: {detail[:400]}"
            ) from None
        except urllib.error.URLError as err:
            raise Failure(f"{method} {path}: {err.reason}") from None
        if not payload:
            return {}
        try:
            return json.loads(payload)
        except json.JSONDecodeError:
            raise Failure(f"{method} {path}: response is not JSON") from None

    def session(self) -> dict:
        return self._request("GET", "/v1/auth/session")

    def _keep_token(self, body: dict) -> dict:
        token = body.get("token") or ""
        if token:
            self.token = token
        account = body.get("account") or {}
        if isinstance(account, dict) and account.get("id"):
            self.account_id = str(account["id"])
        return body

    def bootstrap(self, token: str, username: str, password: str) -> dict:
        return self._keep_token(
            self._request(
                "POST",
                "/v1/auth/bootstrap",
                {"token": token, "username": username, "password": password},
            )
        )

    def login(self, username: str, password: str) -> dict:
        return self._keep_token(
            self._request(
                "POST",
                "/v1/auth/login",
                {"username": username, "password": password},
            )
        )

    def change_password(self, current: str, new: str) -> dict:
        return self._keep_token(
            self._request(
                "POST",
                "/v1/auth/password",
                {"currentPassword": current, "newPassword": new},
            )
        )

    def save(self, jar_path: str, csrf_path: str) -> None:
        # The jar path is kept for callers that still pass -b; API auth is the
        # bearer written to csrf_path (kept name for the existing scripts).
        with open(jar_path, "w", encoding="utf-8") as handle:
            handle.write("# Netscape HTTP Cookie File\n")
        os.chmod(jar_path, stat.S_IRUSR | stat.S_IWUSR)
        with open(csrf_path, "w", encoding="utf-8") as handle:
            handle.write(self.token + "\n")
        os.chmod(csrf_path, stat.S_IRUSR | stat.S_IWUSR)


def read_token(path: str) -> str:
    with open(path, encoding="utf-8") as handle:
        token = handle.read().strip()
    if not token:
        raise Failure(f"setup token file {path} is empty")
    return token


def password_from_env(name: str) -> str:
    value = os.environ.get(name, "")
    if not value:
        raise Failure(f"{name} is not set")
    return value


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=("bootstrap", "login"))
    parser.add_argument("--base", required=True)
    parser.add_argument("--username", required=True)
    parser.add_argument("--jar", required=True)
    parser.add_argument("--csrf-file", required=True)
    parser.add_argument("--token-file")
    args = parser.parse_args(argv)

    client = Client(args.base)
    try:
        if args.command == "bootstrap":
            if not args.token_file:
                raise Failure("bootstrap needs --token-file")
            token = read_token(args.token_file)
            initial = password_from_env("KEEL_ACCOUNT_PASSWORD")
            final = password_from_env("KEEL_ACCOUNT_NEW_PASSWORD")
            if initial == final:
                raise Failure(
                    "KEEL_ACCOUNT_NEW_PASSWORD must differ from KEEL_ACCOUNT_PASSWORD"
                )
            client.session()
            client.bootstrap(token, args.username, initial)
            # Bootstrap does not establish a session. Log in with the initial
            # password, then satisfy the forced change; the final password is
            # the one the browser/CLI lane uses.
            client.session()
            client.login(args.username, initial)
            client.change_password(initial, final)
        else:
            client.session()
            client.login(
                args.username, password_from_env("KEEL_ACCOUNT_PASSWORD")
            )
    except Failure as err:
        print(f"keel-auth: {err}", file=sys.stderr)
        return 1

    try:
        client.save(args.jar, args.csrf_file)
    except OSError as err:
        print(f"keel-auth: write cookie/CSRF files: {err}", file=sys.stderr)
        return 1
    print(
        json.dumps(
            {
                "authenticated": True,
                "username": args.username,
                "accountId": client.account_id,
                "jar": args.jar,
                "csrfFile": args.csrf_file,
            }
        )
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
