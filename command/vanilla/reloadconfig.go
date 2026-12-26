package vanilla

import (
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/command"
)

// The console's commands that read settings files of a running server again.
var (
	reloadConfigSpec = command.Spec{
		Name: commandname.Reloadconfig, Permission: command.Owner,
		Overloads: []command.Runnable{reloadConfig{}},
	}
	reloadPacketLimitsSpec = command.Spec{
		Name: commandname.Reloadpacketlimitconfig, Permission: command.Owner,
		Description: "Reload packet limit config from file",
		Overloads:   []command.Runnable{reloadPacketLimits{}},
	}
)

// noDownloadConfig is what BDS 1.26.70 says first without the file that names where packs are
// downloaded from. Helix sends players no packs, so it never has one.
const noDownloadConfig = "No CDN config file found at: cdn_config.json for dedicated server"

// packConfigFolder is the folder BDS keeps the settings of packs' scripts in.
const packConfigFolder = "config"

// reloadConfig is /reloadconfig.
type reloadConfig struct{}

// Run answers as BDS does without such files: Helix has no packs' scripts to read settings for.
func (reloadConfig) Run(_ command.Source, out *command.Output) {
	out.Also(noDownloadConfig)
	out.Success(messagekey.CommandsReloadconfigSuccess, packConfigFolder)
}

// reloadPacketLimits is /reloadpacketlimitconfig.
type reloadPacketLimits struct{}

// Run reads the packet limits' file again, for the players online too.
func (reloadPacketLimits) Run(src command.Source, out *command.Output) {
	h, ok := hostOf(src, out)
	if !ok {
		return
	}
	if err := h.ReloadPacketLimits(); err != nil {
		out.Errorf("Packet limit config not updated: %v", err)
		return
	}
	out.Print("Packet limit config updated")
}
