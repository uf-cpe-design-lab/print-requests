# Print requests

A Prusa Connect extension that replaces the GitHub-issue print requests of the
CpE Design Lab. Built on Prusa Connect by Prusa Research.

- **Students** use a public portal: they upload models, pick settings and a
  material with backups (for all parts or one file at a time), and follow the
  request through a secret tracking link or by signing in with a link sent to
  their e-mail. Only the domains you allow (such as `ufl.edu`) may submit.
- **Staff** get a **Print requests** page in Connect: a board to approve, ask
  for changes or reject, a conversation with each requester, part and material
  edits, and **Beds**: groups of parts, from one request or many, sliced into
  one G-code file.
- The **Printer station** page is for a tablet by the printers. A free printer
  offers the prepared beds and you press **Start**. **Nothing ever starts by
  itself**, so marking a printer ready never pulls a student job. When a bed
  ends, the card asks which parts came out right. A part you cancelled on the
  printer's screen is already ticked for a reprint, and reprints go back to the
  waiting list.
- **E-mail** keeps every message about a request in one thread: confirmation,
  approval, "3 of 5 parts printed", "ready for pickup".
- **Materials** come from Prusa's Materials extension (the spools you have)
  when it is installed, otherwise from a list on the extension's setup tab.
- **Cameras**: the station shows each printer's camera. A student's tracking
  page shows a snapshot while one of their parts prints, if you give the
  extension a read-only token (see below).

## The workflow

```
student submits ──► confirms e-mail ──► New ──► Approve / Ask for changes / Reject
                                                  │
                         Beds tab: pick waiting parts by material, name the bed,
                         slice them in PrusaSlicer, upload the G-code
                                                  │
                         Station: a free printer ──► Start (you press it)
                                                  │
                         job ends ──► review: good, or reprint (cancelled objects pre-ticked)
                                                  │
                    every part printed ──► "Ready for pickup" e-mail ──► Picked up
```

Downloading a request's models for PrusaSlicer goes through a 15-minute link
on the portal, because Connect passes at most 1 MiB through an extension's own
routes.

## Build

On a Mac with [Homebrew](https://brew.sh):

```bash
brew install go node      # Go 1.26 or newer, Node 22 or newer
scripts/build.sh          # makes release/print-requests
```

The script fetches prusa-connect `v0.1.0-beta.2` into `.core` (the SDK and the
UI library are not on a package registry yet), builds the staff pages and the
Go program for linux arm64, linux amd64 and your Mac, runs the tests and lays
out `release/print-requests` with `checksums.txt`.

To play with everything on this computer, Connect beta.2 with three simulated
printers and the extension installed:

```bash
scripts/play.sh          # Connect on :8080, the portal on :8090. Ctrl+C stops it
```

To try the student portal alone, with no Connect server:

```bash
go run ./cmd/portal-preview -seed      # http://localhost:8090
```

## Run it

[deploy/README.md](deploy/README.md) runs Connect beta.2 in Docker with this
extension, on the lab server or a Pi.

## Settings

Settings → Extensions → Print requests → Settings, in Connect.

| setting | what it does |
| --- | --- |
| `portal_url` | the address students open, such as `https://print.lab.ufl.edu`. E-mailed links use it |
| `allowed_domains` | e-mail domains that may submit and sign in. `ufl.edu` also allows `cise.ufl.edu` |
| `require_confirmation` | a request reaches the board only after the requester opens the e-mailed link |
| `smtp_host`, `smtp_port`, `smtp_username`, `smtp_password`, `smtp_from` | the mail server. Without it the portal shows links on the page and sends nothing |
| `staff_emails` | addresses told about each new request |
| `layer_heights`, `infills`, `supports` | what the form offers |
| `max_upload_mib`, `max_files` | upload limits per request |
| `terms`, `contact`, `lab_name` | text on the portal |
| `camera_token` | a read-only Connect API token, for camera snapshots on tracking pages |

For `camera_token`, make a local account (for example `portal-cameras`) that
can only view the printers, sign in as it, and create an API credential with
the **read** scope under Settings → API credentials. The extension uses it
only to fetch one snapshot of the printer that prints a requester's part,
and shows it only to that requester.

## Layout

| path | what it holds |
| --- | --- |
| `main.go` | the handshake with Connect, the settings, the wiring |
| `internal/app` | what the module does: requests, materials, beds, e-mails, views |
| `internal/portal` | the student portal on its own port, with its pages in `static/` |
| `internal/staff` | the staff routes under the Connect mount |
| `internal/follow` | follows print starts and ends on Connect's event stream |
| `internal/store` | the records, one JSON file in the module's data folder, plus the uploaded files |
| `internal/gcode` | reads time, grams, printer model and object names from sliced files |
| `internal/mail` | SMTP with STARTTLS, in the background, threaded per request |
| `ui/` | the staff pages (Svelte), built into the bundle Connect serves |
| `module.yaml`, `openapi.json` | the manifest and the staff API description |

Records live in `print-requests.json` in the data folder
(`/data/module-data/print-requests` in Docker), next to `files/` (models) and
`print/` (bed G-code). The file holds hashes of tracking and sign-in links,
never the links themselves.

## Not built yet

- Automatic estimates. Staff enter an estimate by hand, and a bed's G-code
  gives the real time and weight. Slicing uploads with Connect's
  server-slicing extension needs each STL wrapped in a 3MF with the lab's
  printer profile. That is the next step.
- Revised files from the requester. Today they say so in a comment and send a
  new request.

## License

Print requests is free software under the [GNU Affero General Public License v3.0](LICENSE).

It builds on parts of [Prusa Connect](https://github.com/prusa3d/prusa-connect), the Go SDK and the `@prusa/connect-ui` component library. Those parts stay under Prusa's own license, OCL v1.1 + Micro v1 + NoSaaS v1 + SWAtt v1.
