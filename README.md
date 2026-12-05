# Print requests

An extension for [Prusa Connect](https://github.com/prusa3d/prusa-connect)
that runs a 3D printing service: people send print requests from a public
portal, staff review them in Connect, lay the parts out on beds, slice the
beds in PrusaSlicer and send them to printers.

It suits any shared printer fleet: a makerspace, a library, a school, a
company's prototyping room or a print farm that takes orders.

## What it does

**For requesters**, on a public portal of its own:

- A request form you set up: a title, an introduction, terms to accept, and
  questions of your own, asked once per request or once per part.
- Several parts per request, each with its own settings: a material with
  backups in order of preference, layer height, infill, supports, copies and
  a note. A 3D preview turns each uploaded model.
- Print-time and filament estimates, on request while filling in the form and
  again after submitting, when Prusa's server-slicing extension is installed.
- A private tracking link, and sign-in by a link sent to their e-mail. No
  passwords. Only the e-mail domains you allow may submit.
- A conversation with staff, and a camera snapshot of the printer while one of
  their parts prints.

**For staff**, on a **Print requests** page in Connect:

- **Requests:** approve, ask for changes, reject or cancel. Write to the
  requester, edit parts, add files.
- **Beds:** group approved parts from one request or many, in a board that
  runs Waiting → To be sliced → Ready to print → Printing → To review → Done.
  - **Open in PrusaSlicer** downloads a project with every part placed and
    named, and each part's settings set on its object. No printer, print or
    filament profile is forced, so you slice with your own.
  - PrusaSlicer uploads the sliced bed straight back. Or drop the project and
    the G-code on the bed. File names are checked, and settings that differ
    from the request are flagged.
  - **Send to printer**, with a warning when the G-code was sliced for
    another printer model.
  - Drop a part while it prints, to reprint it or to drop it from its
    request. Optionally cancel the object on the printer at the same time.
- **Form:** a visual builder for the request form.
- **Materials & setup:** checks of the portal, mail, cameras and
  extensions, and an optional PrusaSlicer profile for better estimates.

**E-mail** keeps every message about a request in one thread: confirmation,
approval, changes asked for, parts printed, ready for pickup. Without a mail
server the portal shows its links on the page instead.

## Requirements

- Prusa Connect **v0.1.0-beta.3** or newer.
- Recommended, both shipped with Connect:
  - **Materials** offers the materials you hold spools of on the form, with
    their colours. Without it, the form has no materials to offer.
  - **Server slicing** gives automatic print-time and filament estimates.

## Install

Download `print-requests-<version>.tar.gz` from the
[releases](https://github.com/uf-cpe-design-lab/print-requests/releases), or
build it (below). It unpacks to a `print-requests/` release folder.

**With Docker:** [deploy/README.md](deploy/README.md) runs Connect with this
extension, Materials and server slicing.

**With a Connect server you run yourself:**

```bash
prusa-connect module add github.com/uf-cpe-design-lab/print-requests@0.1.0 \
  -config <your config.yaml> -from ./print-requests
```

Then open **Settings → Extensions** in Connect, approve what the extension
asks for, and set at least `service_name`, `portal_url` and `allowed_domains`.
The portal listens on port 8090.

## Settings

Settings → Extensions → Print requests → Settings, in Connect.

| Setting | What it does |
| --- | --- |
| `service_name` | The name the portal and the e-mails show. Default "Print service". |
| `portal_url` | The public address of the portal. E-mailed links use it. |
| `allowed_domains` | E-mail domains that may submit and sign in. `example.edu` also allows `cs.example.edu`. Empty allows all. |
| `require_confirmation` | A request reaches staff only after its requester opens the e-mailed link. |
| `pickup_step` | Printed requests wait as "ready for pickup" until staff mark them picked up. Off, they complete at once. |
| `max_upload_mib`, `max_files` | Upload limits per request. |
| `contact` | Who to contact, shown at the foot of the portal. |
| `staff_emails` | Addresses told about each new request. |
| `smtp_host`, `smtp_port`, `smtp_username`, `smtp_password`, `smtp_from` | The mail server. Port 465 uses TLS, others STARTTLS. |
| `camera_token` | A read-only Connect API token, for camera snapshots on tracking pages. |
| `estimate_storage` | The Connect storage automatic estimates slice into. Empty turns them off. |
| `core_url` | Where the extension reaches Connect for camera snapshots. |

The form's title, introduction, terms and questions are set on the **Form**
tab, not here.

### Camera snapshots

Make a local account that can only view printers, sign in as it, and create
an API credential with the **read** scope. Put it in `camera_token`. The
extension fetches a snapshot of a printer only while it prints one of a
requester's parts, and shows it only to that requester.

### Uploads from PrusaSlicer

Add the extension to PrusaSlicer once, as a physical printer:

1. Host type **PrusaLink**.
2. Address `<your Connect address>/api/v1/modules/<instance>/prusaslicer/`,
   shown on the **Materials & setup** tab.
3. API key: a Connect API credential with the **operate** scope.

**Upload** sends the sliced bed to the bed it is named after. Nothing starts
printing until staff send the bed to a printer.

## Build

You need Git, Go 1.26 or newer, and Node 22 or newer.

```bash
scripts/build.sh
```

The Connect SDK and component library are not on a package registry yet. The
script fetches Prusa Connect at `PRUSA_CONNECT_REF` (default
`v0.1.0-beta.3`) into `.core`. It then builds the staff pages, the portal and
the Go program for linux/arm64, linux/amd64 and your computer. It runs the
tests and lays out `release/print-requests` with `checksums.txt`.

To try everything on one computer, run `scripts/play.sh`. It starts Connect
with three simulated printers and the extension installed. To run the portal
alone with sample data, run `go run ./cmd/portal-preview -seed`.

## Tests

```bash
go test ./...                       # the Go half
(cd ui && pnpm test)                # the staff pages
(cd portal-ui && pnpm test)         # the portal
```

## Layout

| Path | What it holds |
| --- | --- |
| `main.go`, `estimator.go` | The handshake with Connect, the settings and the wiring. |
| `internal/app` | Requests, the form, materials, estimates, beds, checks, e-mail and views. |
| `internal/portal` | The public portal on its own port, with its built pages in `static/`. |
| `internal/staff` | The staff routes and the PrusaLink upload routes. |
| `internal/estimate` | Models to 3MF projects, slicing through server slicing, previews. |
| `internal/gcode` | Time, filament, printer model and objects from G-code and binary G-code. |
| `internal/store` | The records, one JSON file in the data folder, and uploaded files. |
| `internal/mail` | SMTP in the background, threaded per request. |
| `ui/` | The staff pages, built into the bundle Connect serves. |
| `portal-ui/` | The portal pages. |
| `ui/src/vendor/` | Components copied from Prusa's library until a release carries them. See its README. |

Records live in `print-requests.json` in the extension's data folder, next to
the uploaded models and the bed files. The file keeps hashes of tracking and
sign-in links, never the links.

## License

Print requests is free software under the
[GNU Affero General Public License v3.0](LICENSE).

It builds on parts of Prusa Connect by Prusa Research: the Go SDK and the
`@prusa/connect-ui` component library. Those parts stay under Prusa's own
license, OCL v1.1 + Micro v1 + NoSaaS v1 + SWAtt v1.
