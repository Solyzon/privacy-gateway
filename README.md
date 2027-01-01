<div align="center">
  <h1>privacy-gateway</h1>

  <p>A local proxy that hides your secrets and personal data from the model before Claude Code or Codex sends them, and puts them back in the answer.</p>

  <p>
    <img alt="Go" src="https://img.shields.io/badge/Go-1.26-00ADD8?style=flat-square&logo=go&logoColor=white">
    <img alt="License" src="https://img.shields.io/badge/license-Apache--2.0-blue?style=flat-square">
  </p>
</div>

## Why

A coding agent reads your `.env`, your database dumps and your logs, and all of it goes to the
model provider. privacy-gateway sits on `127.0.0.1` between the agent and the API. Every
secret or personal value in the request becomes a stable placeholder, and the streamed answer
gets the real value back, including inside the commands the agent runs.

```text
what you have     | 42 | Mme Claire Dubois | +33 6 12 34 56 78 |
what the model    | 42 | Mme Claire Dubois | SZ_PHONE_5c90a3e1b6d2 |
what you read     | 42 | Mme Claire Dubois | +33 6 12 34 56 78 |
```

## What it masks

| Kind      | Examples                                                                                                                                                                                                                                                                                                                                                                                  |
| --------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `SECRET`  | Anthropic, OpenAI, Google, Stripe, GitLab, GitHub, AWS, npm, SendGrid, Hugging Face and Slack keys, JWTs, PEM private keys, URL passwords, `Bearer` and `Basic` headers, `curl -u`, `--password=` and `--token` options, inline `PGPASSWORD=`, `?token=` query values, values of `*_PASSWORD`, `*_TOKEN`, `*_SECRET`, `*_API_KEY` variables, `password` and `token` keys in YAML and JSON |
| `ADDRESS` | postal addresses in address fields, and a number followed by a street type in text                                                                                                                                                                                                                                                                                                        |
| `EMAIL`   | every address except technical mailboxes (`root`, `git`, `postgres`) and example domains                                                                                                                                                                                                                                                                                                  |
| `PHONE`   | French numbers in every usual spelling, international numbers starting with `+`, and any number under a `phone`, `tel` or `fax` key                                                                                                                                                                                                                                                       |
| `IBAN`    | every country, mod 97 checked                                                                                                                                                                                                                                                                                                                                                             |
| `CARD`    | Luhn checked                                                                                                                                                                                                                                                                                                                                                                              |
| `PRIVATE` | any value given to `privacy-gateway hide`                                                                                                                                                                                                                                                                                                                                                 |
| `NIR`     | French social security numbers, key checked                                                                                                                                                                                                                                                                                                                                               |

Dates of birth, identity document, tax and plate numbers, and French company numbers are masked after
their label. So are some thirty more token formats, session cookies and password hashes.

Passwords, birth dates, contract parties, full addresses and key-checked identity numbers are also recognised in English, Spanish, Portuguese, German and Italian.

People's names are masked where they are certain: in a table or a record that also holds an e-mail address, a phone number, or a first name and a street address. The same value always gets the same placeholder, so the model can still count, group and match rows.

A placeholder is an HMAC-SHA256 of the value with a 32-byte key that never leaves the machine,
so the same value always gives the same placeholder. The JSON body is rewritten in place, keeping
key order and escapes, so the provider's prompt cache keeps hitting.

## Install

From the latest release, on macOS or Linux, Intel or ARM:

```bash
os=$(uname -s | tr A-Z a-z); arch=$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
curl -fsSLo privacy-gateway "https://github.com/Solyzon/privacy-gateway/releases/latest/download/privacy-gateway-$os-$arch"
chmod +x privacy-gateway && ./privacy-gateway install
```

Each release lists the `SHA256SUMS` of its binaries. From source, with Go 1.26 or later:

```bash
git clone https://github.com/Solyzon/privacy-gateway.git
cd privacy-gateway
make install
```

`make install` builds the binary and runs `privacy-gateway install`. Either way, `install`:

- copies the binary to `~/.solyzon/privacy-gateway/bin/`;
- registers a `launchd` agent on macOS or a `systemd --user` unit on Linux;
- waits for the gateway to prove it is yours;
- only then sets `ANTHROPIC_BASE_URL=http://127.0.0.1:8787/<secret>` (the next free port when another account holds 8787) in `~/.claude/settings.json`, and
  points `model_provider` of `~/.codex/config.toml` at the gateway when Codex is installed;
- on a Mac with the Claude desktop app, also sets `HTTPS_PROXY` and `NODE_EXTRA_CA_CERTS` in the same file, because the app
  forces its own API address on its Code sessions. Only `api.anthropic.com` is opened, with a certificate authority created
  on your Mac, limited to that name and never added to the keychain. Any other host goes through unread. A proxy or
  certificate you already set is left alone, and `audit` reports it.

Restart your open Claude Code sessions so they pick up the new setting.

## Check and remove

```bash
privacy-gateway status    # one-line summary
privacy-gateway restart   # restarts the gateway, by force when it no longer answers
privacy-gateway audit     # exits 1 on any gap: service down, setting missing, canary leaking, agent talking to the API directly
privacy-gateway stats     # today's requests, speed, errors, cost estimate and addresses, in JSON
privacy-gateway images    # the last images and PDFs, before and after masking, kept in memory only, in JSON
privacy-gateway doubts [--with <ssh host>]          # what was left readable for lack of certainty, without any value
privacy-gateway doubts replay [--with <ssh host>]   # checks these places again with the current rules
privacy-gateway uninstall # removes the setting first, then the service
privacy-gateway uninstall --purge   # also deletes the key, tables, logs and state folder
privacy-gateway update [--check]    # installs the latest signed release; --check exits 10 when one exists
privacy-gateway update --auto=off   # stops the daily update
privacy-gateway status --json       # state in one line
```

On a Mac, `privacy-gateway menubar install` adds an app that shows these figures in the menu bar and
restarts the gateway when it stops answering. It comes from the signed release of the installed
version, and the daily update keeps it current. `privacy-gateway menubar remove` and `uninstall`
remove it. `make menubar` builds it from the sources and installs it.

If the binary is gone, remove `ANTHROPIC_BASE_URL`, `HTTPS_PROXY` and `NODE_EXTRA_CA_CERTS` from `env` in `~/.claude/settings.json`.

## Bypass a session, or always hide a value

```bash
privacy-gateway bypass [--for 15m|1h|session]   # this Claude Code session goes out in clear, 1 hour by default
privacy-gateway bypass off
privacy-gateway hide <value>                    # always masked, even in a sentence
privacy-gateway show <value>                    # masked by mistake, readable from now on
privacy-gateway list
privacy-gateway forget <number>
```

A bypass waits for your click in the menu bar panel (a macOS dialog without the app, the terminal on
Linux), so a prompt injection cannot start it. Traffic still goes through the gateway: passwords, keys
and the values given to `hide` stay masked, and every value sent in clear is counted in the log and the audit.

## Limits

- On a Mac, images and PDFs are read on the machine and the values found are covered with their
  placeholder. A value that cannot be read with certainty stays visible. On Linux, and when a file
  cannot be read, it is sent as it is and the status line says so.
- On a recognised identity document, the portrait is blurred and everything but the printed labels is
  covered. Other photos of people are left as they are.
- A name in a sentence, in an image or in a list without contact details, an address without a number, and short passwords outside a known form stay readable.
- The model only sees the placeholder, so it cannot judge a value, for example a password's
  strength.
- When the gateway is down, the agent fails to connect. Nothing goes out in clear.

## Development

```bash
make verify    # gofmt, go vet, go test
make dev       # test gateway on 127.0.0.1:8788/<.dev/secret>, without touching your settings
make live      # real run with Claude Code behind a recorder, uses a little Anthropic quota
```

## Contributing

Issues and pull requests are welcome, see [CONTRIBUTING.md](./CONTRIBUTING.md).

## Authors

Designed and built by **[Armand OCTEAU](https://github.com/Pomme978)** and
**[Sarah LÉVY](https://github.com/Saaaraaah14)** at [Solyzon](https://solyzon.com), since
October 2026.

## License

Copyright 2026 Solyzon. Licensed under the [Apache License, Version 2.0](./LICENSE).
