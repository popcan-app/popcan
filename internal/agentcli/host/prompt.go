package host

import "github.com/popcan-app/popcan/internal/agentcli"

const (
	noPython = "There is no Python here. Use JavaScript or TypeScript: `bun script.ts` or `bun -e`."

	draftPrompt = `

Your draft of the workspace is in ` + agentcli.WorkspaceDir + `. A greeting or a task on the phone alone needs nothing from it. Before you write or change files there, read ` + agentcli.WorkspaceDir + `/AGENTS.md: it names the one guide for your task. Then AGENTS.local.md and .agents/rules/ there and in the folder you work in, where they exist. Do not read back what you or a tool just wrote.`

	ownToolsPrompt = ` Read, search and edit these files with your own file tools, with absolute paths. They are the same draft skills_save and workspace_edit change: what you write is in it before the next skills_ or workspace_ tool runs, and what those change is in the files after they answer. You can write only below ` + agentcli.WorkspaceDir + `.`

	landPrompt = ` Check with skills_check, test with skills_test, workspace_test or skills_dryrun, delete a file with skills_save or workspace_edit, land with skills_apply or workspace_apply, which check and test by themselves. Files named AGENTS.md, tsconfig.json and .popcan/ are written by Popcan.`

	noShellPrompt = ` You have no shell.`

	onlyShellPrompt = ` Those files are in the sandbox of ` + ShellTool + ` and nowhere else: read, search and edit them with its commands, or with the workspace_ and skills_ tools, which work on the same draft.`

	shellPrompt = `

` + ShellTool + ` runs commands with bash in a sandbox apart from you, with Bun, ripgrep and tsc. ` + noPython + ` It reaches the package registry and nothing else. Nothing keeps running after a command, and the sandbox goes with your turn: only files of the draft stay. tsc -p ` + agentcli.WorkspaceDir + ` checks the types and bun test runs plain logic. Bun is the only package manager: bun install or bun add in a module's folder puts packages into node_modules there, to see what is in them and how to use them; a module may use exactly the versions its package.json pins. These are quick checks only: skills_check, skills_test, workspace_test and skills_dryrun run in the real runner and decide.`

	packagesPrompt = ` After an install your own file tools read the packages' files in ` + agentcli.PackagesDir + `, at the same paths as in ` + agentcli.WorkspaceDir + `.`
)

// filesPrompt says how a run reaches its draft: files for a CLI with file tools of its own, shell for one with ShellTool.
func filesPrompt(files, shell bool) string {
	switch {
	case files && shell:
		return draftPrompt + ownToolsPrompt + landPrompt + shellPrompt + packagesPrompt
	case files:
		return draftPrompt + ownToolsPrompt + noShellPrompt + landPrompt
	case shell:
		return draftPrompt + onlyShellPrompt + landPrompt + shellPrompt
	}
	return ""
}
