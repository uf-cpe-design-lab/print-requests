module github.com/uf-cpe-design-lab/print-requests

go 1.26.11

require github.com/prusa3d/prusa-connect/sdk v0.0.0

// The SDK is not published yet. Point this at a checkout of
// github.com/prusa3d/prusa-connect (scripts/build.sh sets it up in .core).
replace github.com/prusa3d/prusa-connect/sdk => ./.core/sdk
