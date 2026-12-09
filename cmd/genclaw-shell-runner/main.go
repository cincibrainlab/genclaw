// genclaw-shell-runner runs one isolated shell job on an activated Unix socket.
package main

import (
	"log"
	"net"
	"os"

	"github.com/sipeed/picoclaw/pkg/tools"
)

func main() {
	conn, err := net.FileConn(os.Stdin)
	if err != nil {
		log.Fatal("shell runner requires a connected Unix socket")
	}
	if conn.RemoteAddr().Network() != "unix" {
		conn.Close()
		log.Fatal("shell runner accepts only Unix sockets")
	}
	if err := tools.ServeShellRunnerJob(conn); err != nil {
		log.Fatal("isolated shell request could not be served")
	}
}
