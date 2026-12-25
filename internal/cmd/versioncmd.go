package cmd

const versionHelp = `Run nutshell version to print this build's version.`

// versionTool prints this build's version; version takes no other words.
func versionTool(args []string) response {
	if len(args) == 1 {
		return response{Version: "dev"}
	}
	return noArguments()
}
