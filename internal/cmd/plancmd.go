package cmd

const planHelp = `Run nutshell plan --manifest <file> to see each section's state without changing anything:
{"sections": [{"tool", "state", "command", "would_change", "pending", "conflicts", "blocked_by"}]}. Changing nothing
means nutshell writes nothing outside its state folder; the agents' own CLIs, called to list plugins, may refresh
their own caches. done: nothing to do; to-do: applying would change something; pending: only a step of someone else's
is left; conflict: something else is in place; blocked: a section it needs is not done or a program it requires is
missing (need), and it was not dry-run; failed: its dry run failed (failures or error). A manifest holds only
built-in tools; a section of any other tool is refused with a message to write a rebuild note for it instead.
command is nutshell <tool> apply --manifest <file>, which passes the section to the tool on stdin (need also gets
every program the other sections require) and refuses a blocked section with status blocked and blocked_by (exit 4)
before the tool runs. While the skill section is blocked, nutshell skill bundled installs the
bundled skills on their own.`

// planTool prints each manifest section's state without changing anything.
func planTool(args []string) response {
	path, ok := manifestFlag(args[1:])
	if !ok {
		return response{Error: &cliError{"invalid_arguments", "Usage: nutshell plan --manifest <file>"}}
	}
	w, failure := walk(path)
	if failure != nil {
		return *failure
	}
	return response{Sections: w.Plan()}
}
