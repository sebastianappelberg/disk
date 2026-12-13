# Disk

Disk is a CLI tool that helps you identify files that you can remove.


## Motivation

I have a relatively small SSD as my main hard drive and I have to free up space more often than I'd like.
I haven't found any tools that are aggressive in suggesting files to remove, in particular when it comes to development
clutter like `node_modules`, `mod`, `.build`, `dist` and so on. I always have to fall back on manually looking for files.
Luckily it's a highly mechanical exercise, and therefore easy to automate.

## Usage

The primary command is `disk clean`, it will show a TUI with a table of files and folders that have been marked as candidates for deletion.

Examples of files and folders it will suggest:
- Clutter in the form caches, dependency folders, build folders, etc. above a given size and age.
- Steam games you haven't played in a while.
- Movies and TV shows that are easy to get a hold of even if you delete them.
- On macOS: caches, logs and Xcode data that nothing has touched in a while, whatever `<path>` is (see below).

To execute it run:
```
disk clean <path>
```
It has the following flags, though hopefully the defaults are good enough that you don't have to bother with them: 
```
Flags:
  -c, --cache-min-age int   Minimum age of macOS cache entries to include in analysis results specified in days. (default 30)
  -h, --help                help for clean
  -p, --max-playtime int    Maximum playtime of games to include in analysis results specified in hours. (default 20)
  -a, --min-age int         Minimum age of files to include in analysis results specified in days. (default 90)
  -s, --min-size int        Minimum size of files to include in analysis results specified in megabytes. (default 50)
```

### macOS caches

On macOS, `disk clean` always suggests entries from the following locations, no matter which `<path>` you pass.
Caches and developer data in them are regenerated when needed, at the cost of a re-download or a rebuild. Logs are not
regenerated, but they're disposable: removing them only loses log history.
Every file and folder directly inside a location is its own row; symlinks and locations reached through a symlink are
skipped.

| Location | Contents |
|---|---|
| `~/Library/Caches` | App and tool caches (Homebrew, go-build, pip, Yarn, JetBrains, ...). |
| `~/Library/Logs` | Logs and crash reports. |
| `~/Library/Developer/Xcode/DerivedData` | Xcode build output and indexes per project. |
| `~/Library/Developer/Xcode/{iOS,watchOS,tvOS,visionOS} DeviceSupport` | Debug symbols per device OS version, copied again when a device is connected. |
| `~/Library/Developer/CoreSimulator/Caches` | Simulator caches. |
| `~/Library/Developer/Xcode/DocumentationCache` | Downloaded developer documentation. |
| `~/Library/Developer/Xcode/UserData/Previews` | SwiftUI preview simulators. |

An entry is suggested when it's at least `--min-size` and nothing inside it has been modified for `--cache-min-age` days
(30 by default). Tools tend to write deep inside their cache folder, so the last modification of anything inside the entry
is used rather than the entry's own date. `--min-age` doesn't apply to these entries.

Other suggestions inside these locations, e.g. a `cache` folder in `~/Library/Caches`, are left to these rules too.

`~/.cache` is deliberately not scanned, because tools keep credentials there too.

The cache analyzer deliberately doesn't cover Xcode `Archives` (needed to symbolicate crash reports), simulator devices
or iPhone backups. This only limits the cache analyzer: the clutter, games and media rules still apply to folders under
`<path>` as usual.

The two other commands are there to help you find the appropriate `path` to run `disk clean` on.
```
disk usage
```
That outputs:
```
Disk    Size    Used    Available
C:\     464GB   410GB   54GB
D:\     931GB   387GB   544GB
Total:  1395GB  797GB   598GB
```

And
```
disk tree <path>
```
That outputs:
```
<path>: 11kB
├── file1: 1kB
├── file2: 2kB
└── file3: 8kB
```

The `disk tree` command has the following flags, where the `-d` flag is quite handy:
```
Flags:
  -d, --depth int   Depth of the tree structure. (default 1)
  -h, --help        help for tree
```

## Installation

Windows:
```
scoop bucket add disk https://github.com/sebastianappelberg/scoop-bucket 
scoop install disk
```

MacOS:
```
brew tap sebastianappelberg/homebrew-tap
brew install disk
```

On macOS, `disk clean` moves items to the Trash through Finder, so Finder's "Put Back" works. The first deletion may
show a prompt asking to let your terminal control Finder. If you deny it, deletions fail with a "not allowed to control
Finder" error; you can allow it later under System Settings > Privacy & Security > Automation. Symbolic links are never
moved to the Trash on macOS; deleting one fails with an error naming the link, and nothing in that item is moved.

Using Go:
```
go install github.com/sebastianappelberg/disk@latest
```

## Contributing

The easiest way to contribute is to take a look at the [clutter_folders.json](/pkg/config/clutter_folders.json) and
[unsafe_folders.json](/pkg/config/unsafe_folders.json) and see if there are folders that you think should be included 
for consideration when running `disk clean`. Other contributions are of course welcome. Please make sure your pull request
contains a description containing the motivation for the changes.

## Releasing

Releases are managed with [GoReleaser](https://goreleaser.com). To create a new release, tag the commit and push the tag:
```
git tag v0.x.x
git push origin v0.x.x
```

GoReleaser will then build binaries for Linux, Windows, and macOS and publish a GitHub release. It also updates the Scoop bucket and Homebrew tap automatically.

## License

This project is licensed under the MIT License. See the [LICENSE](./LICENSE) file for details.

## Acknowledgements

Shoutout to the following projects:
- https://github.com/Kei-K23/trashbox
- https://github.com/go-ole/go-ole
- https://github.com/razsteinmetz/go-ptn
- https://github.com/andygrunwald/vdf
- https://github.com/spf13/cobra
- https://github.com/charmbracelet

