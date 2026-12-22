package gpsp

import (
	"sync"
	"wwfc/common"
	"wwfc/ffclimit"
	"wwfc/gpcm"
	"wwfc/logging"
)

var ServerName = "gpsp"

func StartServer(reload bool) {
}

func Shutdown() {
}

// addresses: the client address of each open connection, for the rate limit (batch 97).
var addresses sync.Map

func NewConnection(index uint64, address string) { addresses.Store(index, address) }

func CloseConnection(index uint64) { addresses.Delete(index) }

func HandlePacket(index uint64, data []byte) {
	moduleName := "GPSP"

	// Audit fix: invoked via RPC (net/rpc runs each call in its own goroutine with no recover of its own) for
	// every packet a client sends - one bad packet must never take the whole backend down.
	defer func() {
		if r := recover(); r != nil {
			logging.Error(moduleName, "Recovered from panic:", r)
		}
	}()

	if a, ok := addresses.Load(index); ok && !ffclimit.Allow(ffclimit.GPSPPacket, ffclimit.IPOf(a.(string))) {
		return
	}

	// TODO: Handle split packets
	message := ""
	for _, b := range data {
		message += string(b)
	}

	commands, err := common.ParseGameSpyMessage(message)
	if err != nil {
		logging.Error(moduleName, "Error parsing message:", err.Error())
		logging.Error(moduleName, "Raw data:", logging.RawDataForLog(message))
		replyError(moduleName, index, gpcm.ErrParse)
		return
	}

	for _, command := range commands {
		switch command.Command {
		default:
			logging.Error(moduleName, "Unknown command:", logging.SafeValue(command.Command))
			logging.Error(moduleName, "Raw data:", logging.RawDataForLog(message))
			replyError(moduleName, index, gpcm.ErrParse)

		case "ka":
			err = common.SendPacket(ServerName, index, []byte(`\ka\\final\`))

		case "otherslist":
			err = common.SendPacket(ServerName, index, []byte(handleOthersList(command)))

		case "search":
			err = common.SendPacket(ServerName, index, []byte(handleSearch(command)))
		}
	}
	if err != nil {
		logging.Error(moduleName, "Failed to send packet:", err)
	}
}
