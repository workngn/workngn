#!/bin/bash
# Puts the app's own program together quickly, for the check of a pull request: build.sh, WORKNGN_QUICK. The code is the same,
# but the program is about twice as large. Cargo starts this only for our own code, so the libraries from the cache still fit.
[[ " $* " != *" --crate-name workngn "* ]] || set -- "$@" -C lto=thin -C codegen-units=16
exec "$@"
