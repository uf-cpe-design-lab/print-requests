# Run Connect beta.2 with print requests in Docker

For the lab server or a Raspberry Pi with a 64-bit system.

## 1. Build the extension

On your Mac, in the repository:

```bash
scripts/build.sh
```

## 2. Put four things in one folder on the server

```
prusa-connect/
  compose.yaml        # this folder's
  config.yaml         # this folder's: beta.2's config with the extension listed
  print-requests/     # release/print-requests from step 1
```

From the Mac, for example:

```bash
ssh lab-server mkdir -p prusa-connect
scp deploy/compose.yaml deploy/config.yaml lab-server:prusa-connect/
scp -r release/print-requests lab-server:prusa-connect/
```

To try it on the Mac first, run the same steps in a folder on the Mac with
Docker Desktop or OrbStack.

## 3. Start Connect

```bash
cd prusa-connect
docker compose up -d
docker compose ps        # healthy within 30 seconds
```

Open `http://<server>:8080/` and answer the setup wizard. Choose local
accounts for staff sign-in.

## 4. Switch the extension on

In Connect, open **Settings → Extensions**. **Print requests** is listed.
Install it and approve what it asks for:

- a data folder: its records and the uploaded models
- **listen tcp 8090**: the student portal
- an upload route of up to 512 MiB: bed G-code
- observe, operate and read_storage: following and starting the beds you start
- a call to the materials extension: the material list
- the mail server as an outside connection

Install **Materials** too if you want the form to offer the spools you have.

Then open the extension's **Settings** and set at least `portal_url` and the
`smtp_*` keys. Its **Materials & setup** tab on the Print requests page shows
whether the portal, the mail server and the cameras work.

The portal is at `http://<server>:8090/`. **Print requests** and **Printer
station** are in the left rail.

## 5. Printers

Add each printer from **Add a printer** in Connect: the USB-drive file, then
Approve. Add each printer's camera on its Cameras tab for the station.

## Updating the extension

Raise `version` in `module.yaml`, run `scripts/build.sh`, copy
`release/print-requests` over the server's `print-requests/`, and press
**Update** on its card in Settings → Extensions. Records stay.

## Backups

Everything the extension keeps is in the `prusa-connect_prusa_connect_data`
volume, under `module-data/print-requests`. Back up that volume, and
`prusa-connect_prusa_connect_config` for Connect itself.

## Behind HTTPS

To give students `https://print.lab.ufl.edu`, put a reverse proxy (Caddy,
nginx, or the university's) in front of port 8090. Make it send
`X-Forwarded-Proto: https`, and set `portal_url` to that address. The portal
then marks its sign-in cookie secure.
