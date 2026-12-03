package selfupdate

// ReleaseKey is the minisign public key (its base64 line) that signs each release's
// checksums.txt, as checksums.txt.sig. Self-update refuses a release whose checksums.txt
// isn't signed with it, unless told to allow that (AllowUnsigned).
//
// While it's empty, as in development builds, the signature isn't checked: the download is
// still checked against checksums.txt, and a line says the signature wasn't.
//
// To set it: go run ./tools/signsum keygen, commit the public key here, and store the
// secret key as the RELEASE_SIGNING_KEY repository secret, which goreleaser's signs step
// uses (.goreleaser.yaml).
const ReleaseKey = "RWRvYiPVsUhuyB1GJo06Hnc0wsxW2VTA2ytBONvPlqLmZ4yAq3HOJV+1"

// TeamID is the Apple team ID that signs the macOS release binaries. When it's set (goreleaser
// sets it from MACOS_TEAM_ID with -ldflags -X), self-update on macOS only installs binaries
// signed with a Developer ID certificate from that team. Development builds leave it empty and
// check only that the binary's signature is valid.
var TeamID = ""
