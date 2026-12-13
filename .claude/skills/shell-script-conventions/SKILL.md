---
name: shell-script-conventions
description: Conventions for this project's shell scripts, covering portability, version compatibility, running under MSYS2 on Windows, and how to call commands. Use when writing, editing, or reviewing any `.sh` or `.bash` file here.
---
# Shell Script Conventions

Shell script files with the `.bash` extension must be implemented using only features available up through Bash version 3, since they need to run under Bash version 3 on macOS.

Files with the `.sh` extension should generally be implemented using only POSIX shell features, so that they are executable with Bash POSIX mode, Dash, and BusyBox Ash. However, `local` variable declarations are not part of POSIX shell features, but they can be used as they are available in the shells listed above.

Special shell variables like `$IFS` can be overridden with `local` declarations. Shell scoping is dynamic, not lexical, so this override remains in effect for the function itself and for any functions it calls (until they return) — but it still does not affect the outer scope, i.e. the code that called the function where it was declared.

Pass options to the commands a script calls in their long form, such as `file --brief --mime-type` rather than `file -b --mime-type`, so that the script reads without looking up each option. Use the short form only when a command on a target platform lacks the long one, as many BSD and BusyBox utilities do.

## MSYS2 on Windows

Scripts also run on Windows under MSYS2. Commands a script calls may be MSYS2 programs, which see POSIX paths, or native Windows programs, such as many tools installed by mise, which do not. Write scripts so that they work with either.

- Special files such as `/dev/stdin`, `/dev/stdout`, `/dev/stderr`, `/dev/fd/N`, `/dev/tty` and `/dev/null` work in the shell's own redirections, such as `read -r line </dev/stdin`, but do not pass their names to a command as file name arguments, such as `jq . /dev/stdin`: a native Windows program cannot open them. Redirect or pipe instead, such as `jq . <file` or `... | jq .`. Process substitution, `<(...)`, passes a `/dev/fd/N` name, so do not use it with such commands either.
- Do not rely on `/dev/tty`. Prompt on stderr and read from stdin, after checking that stdin is a terminal with `test -t 0`.
- MSYS2 converts arguments that look like POSIX paths, such as `/tmp/foo`, into Windows paths when it calls a native program. This also changes arguments that only look like paths, such as `/c` or a pattern that starts with `/`. Set `MSYS2_ARG_CONV_EXCL` for the call to stop the conversion where it gets in the way.
