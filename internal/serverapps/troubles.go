package serverapps

import "github.com/popcan-app/popcan/internal/machines/wire"

// Troubles are the sentences the panel has for the same codes, "other" the one for every other code.
var Troubles = map[string]string{
	CodeLimit:         "The app needed more memory than it may take, so it was ended. Give it more.",
	CodeEnded:         "A program of the app ended by itself and is left off. Most likely the fault is in the app, not in anything you did. Try again. If it happens again, remove the app and take another one.",
	CodeUnhealthy:     "It started, but its page does not answer. Most likely the fault is in the app, not in anything you did. Try again. If it happens again, remove the app and take another one.",
	CodeGone:          "A program of the app is no longer there. Start the app again, and Popcan makes it anew.",
	CodeNoData:        "Its data is not on this server. Bring it back from a copy. Popcan does not start it empty by itself.",
	CodePlacement:     "The server has another copy of this app than the one Popcan knows. Try again in a few minutes. If it stays so, restart the server.",
	CodeOtherPlan:     "The app runs with other settings than the ones Popcan keeps. Restart it, and it runs with those.",
	CodeMemory:        "There is not enough memory for it beside your other apps. Stop another app or give this one less.",
	CodeUnreadable:    "Popcan cannot read what it kept of the app. Send its file again, or remove the app.",
	CodeDisk:          "The server's disk is nearly full. Make room, then try again.",
	CodeDiskAway:      "The disk with this app is not connected. Nothing was erased. Check the cable and the power of the disk. When it is back, an app that was on starts by itself.",
	CodeDiskTrouble:   "The disk with this app is connected, but Popcan cannot use it now. Nothing of the app was erased. The page Disks says what to do. Once the disk works again, an app that was on starts by itself.",
	CodeDiskLeft:      "The disk you chose has files from an earlier app of this name. Popcan left them as they are and installed nothing. Choose another disk.",
	CodePlaceAway:     "No copy was made, because none of the places for your backups can be reached. If it is a disk, connect it. Then try again.",
	CodeValue:         "A password of this app is no longer in Stash, and the app does not start without it. Enter it if you still have it. If not, remove the app with its data and install it again.",
	CodeLost:          "The server this app was on is gone from Popcan, and its data with it. Bring the app back from a copy, on a server you have.",
	CodeElsewhere:     "The app wants something of an app on another server. Shared folders and connections work only between apps on one server. Move one of the two first.",
	CodeBefore:        "An app of this name has data on that server already. Delete that first, or choose another server.",
	CodeTaken:         "A shared folder of this app has files in it on the other server already. Popcan does not mix the two. Move those files away, or choose another server.",
	CodeDiffers:       "What arrived on the other server is not the same as here, so the app stayed where it was. Try again.",
	CodeAway:          "The part of the server that runs apps does not answer. Wait a minute and look again. If it stays so, restart the server.",
	CodeRefuses:       "The part of the server that runs apps answers, but did not do what Popcan asked it for. Try again. If it stays so, restart the server.",
	CodeHost:          "The server lacks something that only the setup of Popcan brings, so waiting does not help. Run that setup once more as root on the server, then try again.",
	CodeInterrupted:   "Popcan was restarted in the middle of it. Try again.",
	CodeCopy:          "A copy of its data could not be made or read. Try again. If the app stays off, bring back another copy.",
	CodeEngine:        "The part of the server that runs apps refuses to start anything. Turn apps off and on, and restart the server if that does not help.",
	CodeRegistry:      "The place its programs come from did not answer as it should. Try again later.",
	CodeRegistryLimit: "Too many downloads from the place its programs come from. Try again in an hour.",
	CodePart:          "The app works, but one of its programs stopped and is left off. If you miss something in the app, restart it.",
	CodeAddress:       "The app needs an address of its own before it can start, and there is none yet. Set one up first.",
	CodeSecure:        "This app needs a secure address, one that begins with https. Your browser does not let it work at any other. Set one up first.",
	CodeBroken:        "This app does not work at the moment. Popcan tests it every night and offers it again once it works. Until then, take another one.",
	CodeNotBuilt:      "This version of Popcan cannot do this yet. Nothing was changed.",
	string(StepPull):  "The download did not work. Check that the server reaches the internet, then try again.",
	"other":           "This did not work, and Popcan does not know why. Most likely the fault is in the app, not in anything you did. Try again. If it happens again, remove the app and take another one.",
}

// SetupHint goes with CodeHost wherever there is no panel to show the command.
const SetupHint = " The command is: " + wire.SetupCommand + " (on a server that helps another one, with --helper at its end)"

// Trouble says to an agent why a job ended, when that lies with the server and not with the app or its file.
func Trouble(code string) string {
	switch code {
	case CodeHost:
		return Troubles[code] + SetupHint
	case CodeEngine, CodeRefuses, CodeAway, CodeDisk, CodeDiskAway, CodeDiskTrouble, CodeDiskLeft, CodePlaceAway, CodeMemory:
		return Troubles[code]
	}
	return ""
}
