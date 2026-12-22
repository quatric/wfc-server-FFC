package nas

import (
	"net"
	"net/http"
	"strconv"
	"wwfc/ffclimit"
	"wwfc/logging"

	"github.com/logrusorgru/aurora/v3"
)

func handleConnectionTest(w http.ResponseWriter, r *http.Request) {
	response := "\n"
	response += `            <!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Transitional//EN" "http://www.w3.org/TR/xhtml1/DTD/xhtml1-transitional.dtd">` + "\n"
	response += `            <html>` + "\n"
	response += `            <head>` + "\n"
	response += `            <title>HTML Page</title>` + "\n"
	response += `            </head>` + "\n"
	response += `            <body bgcolor="#FFFFFF">` + "\n"
	response += `            This is test.html page` + "\n"
	response += `            </body>` + "\n"
	response += `            </html>` + "\n"
	response += `          `

	w.Header().Set("Content-type", "text/html")
	w.Header().Set("Content-Length", strconv.Itoa(len(response)))
	w.Header().Set("X-Organization", "Nintendo")
	w.Header().Set("Connection", "Keep-Alive")
	w.WriteHeader(200)
	_, err := w.Write([]byte(response))

	// The game runs this test before it logs in (error 52100 when it fails), so this line shows whether a console
	// that can't connect reached the server at all. Capped per address: a login makes one or two of these.
	ip := ffclimit.IPOf(r.RemoteAddr)
	if p := net.ParseIP(ip); p != nil && p.IsLoopback() {
		return // the server's own check, every 2 minutes
	}
	if !ffclimit.Allow(ffclimit.ConnTestLog, ip) {
		return
	}
	if err != nil {
		logging.Warn("NAS", "Internet test from", aurora.Cyan(ip), "not answered:", err)
		return
	}
	logging.Info("NAS", "Internet test from", aurora.Cyan(ip), "answered")
}
