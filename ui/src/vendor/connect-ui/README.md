# Components copied from `@prusa/connect-ui`

These components were written for Prusa Connect's component library and are
under review there. They are not in a published release yet, so this module
carries a copy:

| Component | Upstream pull request |
|---|---|
| `MaterialArt`, `MaterialSwatch` photo | [prusa3d/prusa-connect#186](https://github.com/prusa3d/prusa-connect/pull/186) |
| `MaterialPill` | [prusa3d/prusa-connect#191](https://github.com/prusa3d/prusa-connect/pull/191) |
| `ModelViewer` | [prusa3d/prusa-connect#190](https://github.com/prusa3d/prusa-connect/pull/190) |

Changes from upstream: imports of other library components go through
`@prusa/connect-ui/primitives`, and the texts come from `i18n.ts`, because the
published library's catalogue does not hold them yet.

`ui/src/vendor` is the copy to edit. `scripts/sync-vendor.sh` copies it to
`portal-ui/src/vendor`, and a test fails when the two differ.

Once a Prusa Connect release ships these components, the `upstream` branch
of this repository imports them from the library and deletes this folder.
