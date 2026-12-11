<p align="center"><img src="assets/logo.svg" width="128" alt="vic3-crash-analyzer logo"></p>

# vic3-crash-analyzer

Points at the mods involved in a Victoria 3 crash.

When a heavily modded game crashes, `exception.txt` says only `(function-name not available)`
for every frame, and the usual advice is to disable mods in batches until the crash stops.
This tool reads the crash's `minidump.dmp` instead and lists the mods whose content the
crashed thread was using at the moment of the crash.

```text
victoria3_01260915_140252  (2026-10-15 14:02, Victoria 3 1.13.11, 193 mods)
  Crash: read of address 0x0 (null pointer) at victoria3.exe+0x1604877
  Mods whose content the crashed thread was using, strongest evidence first:
    1. Army Planner: file apl_buildings.txt
    2. Robot Labour: pm_rl_substitution_0; building_livestock_ranch (overrides base game) (also in ...)

victoria3_01260919_181349  (2026-10-19 18:13, Victoria 3 1.13.11, 196 mods)
  Crash: read of address 0x120 (null pointer) at victoria3.exe+0x15715e2
  Mods whose content the crashed thread was using, strongest evidence first:
    1. Victorian Century: concept_indian_subcontinent_short; concept_indian_subcontinent_desc; ...
  Interface functions: GetName, GetStateRegion, l_english, Province, GetConceptTip

Same crash site in several dumps (likely one bug):
  called from victoria3.exe+0x30b2d16: victoria3_01260925_230329, victoria3_01260917_235004
```

## Usage

Download the zip from [Releases](https://github.com/ayonitemib/vic3-crash-analyzer/releases/latest),
unzip it and double-click `vic3-crash-analyzer.exe`. It reads every crash in
`Documents/Paradox Interactive/Victoria 3/crashes` and keeps the window open until you press
Enter. The program isn't code-signed, so Windows may say it "protected your PC": choose
**More info**, then **Run anyway**.

From a terminal:

```sh
vic3-crash-analyzer                      # every folder in Documents/Paradox Interactive/Victoria 3/crashes
vic3-crash-analyzer path/to/crash-folder # one crash
```

The game and workshop folders are found through Steam; `-game`, `-workshop` and `-mods`
override them.

## How it works

1. **Read the dump.** `internal/minidump` parses the exception record, threads, modules and
   captured memory ranges of the Windows minidump format.
2. **Scan the crashed thread's stack.** The game ships without symbols, but the script keys,
   file names and interface functions it was working with live on the heap, and the stack
   holds pointers to them. `internal/stackscan` follows every 8-byte stack word into captured
   memory and keeps the ASCII and UTF-16 strings it finds.
3. **Index the playset.** `internal/modindex` reads the mod list from the crash's `meta.yml`,
   finds each mod's folder by name, and records which mod (or the base game) defines each
   top-level script key, GUI type, English localization key and file. Each mod's index is
   saved in `%LocalAppData%\vic3-crash-analyzer` (about 10 MB for 200 mods) and reused until
   one of the mod's files changes, so only the first run reads every mod.
4. **Rank.** `internal/analyze` matches the stack strings against the index. A file a mod
   ships counts twice as much as a key it defines; evidence that several mods share is split
   between them, and a key that overrides the base game counts half.
5. **Group.** Crashes at the same address, or for a jump to a garbage address, called from
   the same place, are reported together as one bug.

## Privacy

A minidump holds part of the game's memory, including environment variables, file paths with
your user name, and anything else the process had loaded. The report prints only strings that
match a game or mod identifier, so none of that appears in it. Share the report, not the dump.

## Limits

- This is evidence, not proof. A mod listed first was in use when the game crashed, which
  makes it the best place to start looking; the base game can still be at fault.
- Mod files are read as they are now. If a mod updated after the crash, its keys may differ.
- Mods are matched by display name. A mod renamed since the crash shows as "not found".
- Victoria 3 on Windows only.

## Development

```sh
go vet ./...
go test ./...
```

Tests build synthetic minidumps (`internal/minidump/dumptest`); real dumps never go in the
repository.
