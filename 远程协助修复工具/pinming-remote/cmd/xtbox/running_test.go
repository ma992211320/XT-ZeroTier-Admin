package main

import "testing"

func TestRunningMatchesFullInstalledPath(t *testing.T) {
	paths := []string{`C:\Program Files\XT\Client.exe`}
	running, known := runningForPaths(paths, []runningProcess{{name: "client.exe", path: `c:\program files\xt\CLIENT.exe`, readable: true}})
	if !running || !known {
		t.Fatal("matching process must be running")
	}
	running, known = runningForPaths(paths, []runningProcess{{name: "Client.exe", path: `D:\Other\Client.exe`, readable: true}})
	if running || !known {
		t.Fatal("same filename in another directory is not the installed app")
	}
	running, known = runningForPaths(paths, []runningProcess{{name: "Client.exe", readable: false}})
	if running || known {
		t.Fatal("unreadable process must not be assumed running or stopped")
	}
	running, known = runningForPaths(paths, nil)
	if running || !known {
		t.Fatal("no matching process means stopped")
	}
	running, known = runningForPaths(append(paths, `D:\XT-beta\Client.exe`), []runningProcess{{name: "Client.exe", path: `D:\XT-beta\Client.exe`, readable: true}})
	if !running || !known {
		t.Fatal("beta installation must also be recognized")
	}
}
