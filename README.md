# sharkie
playstation 4 emulator uwu
🦈🦈🦈🦈🦈🦈
## Getting the source

Patched dependencies live in `third_party/` as git submodules (wired up via
`replace` directives in `go.mod`), so clone recursively:

```sh
git clone --recursive https://github.com/LamkasDev/sharkie.git
# or, in an existing checkout:
git submodule update --init --recursive
```

To pull everything later: `git pull --recurse-submodules`.

`temp/` is git-ignored scratch space for reference repos and local notes.
