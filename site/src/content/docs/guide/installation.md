---
title: Installation
description: Install the command line tool, one file without dependencies.
---

Nosquare is one program file for Linux, macOS and Windows.

## Download

Take the archive for your system from the [releases page](https://github.com/layer87-labs/nosquare/releases/latest), unpack it and put `nosquare` into a folder of your `PATH`.

macOS and Windows warn before the first start, because the program is not signed by a developer registered with Apple or Microsoft. [Check a download](https://github.com/layer87-labs/nosquare/blob/main/SECURITY.md#check-a-download) says how to compare the checksum, verify the signature and start the program after that.

## Build it with Go

If you prefer: [Go](https://go.dev/dl/) 1.21 or newer fetches the version the program asks for by itself.

```sh
go install github.com/layer87-labs/nosquare/cmd/nosquare@latest
```

Check it:

```sh
nosquare --version
```

`nosquare view` and `nosquare export html` need the 3D viewer inside the program. Build it from a checkout, see below.

## Pin a version

The format of the files can still change. For a building you care about, install a fixed version and update on purpose:

```sh
go install github.com/layer87-labs/nosquare/cmd/nosquare@v0.14.1
```

The building says in `nosquare.yaml` which versions it works with. Another version refuses to touch it.

## The viewer

Downloads contain it: `nosquare view my-house` opens it in your browser. Or use the [viewer on this site](../../viewer/) and drop your `derived/geometry.json` onto it, or build your own copy: see the [viewer component](../../reference/viewer/).

## Work on the program

```sh
git clone https://github.com/layer87-labs/nosquare
cd nosquare
npm --prefix viewer ci && npm --prefix viewer run build
CGO_ENABLED=0 go build -tags viewer ./cmd/nosquare     # without the tag everything but the 3D view works
go test ./...
```
