package stats

import "github.com/popcan-app/contracts/ingest"

// Flag says "on this day, yes".
type Flag uint8

const (
	SetupAccess Flag = iota
	SetupServices
	SetupBackups
	SetupAgent
	SetupAllow
	SetupStash
	SetupPower
	LookChanged
	PhoneTakeover
	PhoneLogOpened
	NetRules
	AppNote
	InboxReply
	UsedCall
	UsedSMS
	UsedDeviceSpeech
	AgentDay
	UsedMCP
	BackupMade
	BackupAway
	BackupFailed
	BackupMovedOut
	BackupMovedIn
	RestoreDropped
	flagEnd
)

// Count adds up during a day.
type Count uint8

const (
	PhoneReadyMinutes Count = iota
	PhoneWatchMinutes
	PhoneUpdates
	PhoneRollbacks
	PhoneComebacks
	ChatsStarted
	TasksRuns
	SkillsRuns
	SkillsRunsOK
	RepairsDone
	RepairsFixed
	BackupsRestored
	countEnd
)

// Gauge is the highest value of a day.
type Gauge uint8

const (
	PhoneApps Gauge = iota
	SkillsCount
	ServerAppsCount
	MachinesCount
	gaugeEnd
)

func (f Flag) key() (string, bool) {
	names := [flagEnd]string{
		SetupAccess: ingest.KeySetupAccess, SetupServices: ingest.KeySetupServices, SetupBackups: ingest.KeySetupBackups,
		SetupAgent: ingest.KeySetupAgent, SetupAllow: ingest.KeySetupAllow, SetupStash: ingest.KeySetupStash, SetupPower: ingest.KeySetupPower,
		LookChanged: ingest.KeyLookChanged, PhoneTakeover: ingest.KeyPhoneTakeovers, PhoneLogOpened: ingest.KeyPhoneLogOpened,
		NetRules: ingest.KeyNetRules, AppNote: ingest.KeyInboxAppNotes, InboxReply: ingest.KeyInboxReplies,
		UsedCall: ingest.KeyUsedCalls, UsedSMS: ingest.KeyUsedSMS, UsedDeviceSpeech: ingest.KeyUsedDeviceSpeech, AgentDay: ingest.KeyAgentDay, UsedMCP: ingest.KeyUsedMCP,
		BackupMade: ingest.KeyBackupsMade, BackupAway: ingest.KeyBackupsAway, BackupFailed: ingest.KeyBackupsFailed,
		BackupMovedOut: ingest.KeyBackupsMovedOut, BackupMovedIn: ingest.KeyBackupsMovedIn, RestoreDropped: ingest.KeyBackupsRestoreDropped,
	}
	if f >= flagEnd {
		return "", false
	}
	return names[f], true
}

func (c Count) key() (string, bool) {
	names := [countEnd]string{
		PhoneReadyMinutes: ingest.KeyPhoneReadyMinutes, PhoneWatchMinutes: ingest.KeyPhoneWatchMinutes, PhoneUpdates: ingest.KeyPhoneUpdates,
		PhoneRollbacks: ingest.KeyPhoneRollbacks, PhoneComebacks: ingest.KeyPhoneComebacks, ChatsStarted: ingest.KeyChatsStarted,
		TasksRuns: ingest.KeyTasksRuns, SkillsRuns: ingest.KeySkillsRuns, SkillsRunsOK: ingest.KeySkillsRunsOK,
		RepairsDone: ingest.KeyRepairsDone, RepairsFixed: ingest.KeyRepairsFixed, BackupsRestored: ingest.KeyBackupsRestored,
	}
	if c >= countEnd {
		return "", false
	}
	return names[c], true
}

func (g Gauge) key() (string, bool) {
	names := [gaugeEnd]string{
		PhoneApps: ingest.KeyPhoneApps, SkillsCount: ingest.KeySkillsCount, ServerAppsCount: ingest.KeyServerAppsCount, MachinesCount: ingest.KeyMachinesCount,
	}
	if g >= gaugeEnd {
		return "", false
	}
	return names[g], true
}
