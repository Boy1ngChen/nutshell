## You have no shell

You run with only the Read, Grep and Glob tools: you cannot run git, a build, tests, a tool's `--help` or any other command, and you cannot write a file. Where this prompt tells you to run a command, do this instead:
- When "This review" names a patch ("Patch: <path>"), the change is in it: read it instead of running `git diff`, `git status`, `git log` or `git show`. For a working tree it holds the diff against HEAD, every untracked file as a new file, and the summary of mode changes.
- Check everything else by reading files. What only a command could show (a tool's `--help`, the history in `git log`, a test result), you cannot check.

After the Findings block, list what you could not check for lack of a shell, one line each, with the command that would check it:

```
Unverified (no shell): <what you could not check>: <the command that would check it>
```

Write `Unverified (no shell): none` when there is nothing.
