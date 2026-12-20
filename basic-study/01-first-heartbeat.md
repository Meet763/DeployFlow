# 1. Write a tiny Go server and agent

An agent can be as small as a program that sends one message. In this exercise, both programs run on your laptop. You will be able to see both ends of the conversation.

**You need** Go and a text editor. Open PowerShell and run `go version`. Use the project's Go 1.24 or later toolchain so you can reuse it for the real agent. If the command is missing, install Go for your operating system, open a new terminal, and try again. [Go installation instructions](https://go.dev/doc/install)

## Terminal A — make the program that listens

On Windows, create a new practice folder and open a new file. These examples run by filename and use libraries supplied with Go.

```powershell
New-Item -ItemType Directory -Path "$HOME\deployflow-heartbeat-lab"
Set-Location "$HOME\deployflow-heartbeat-lab"
notepad server.go
```

Paste this into `server.go` and save it with the `.go` extension.

```go
package main

import (
    "fmt"
    "log"
    "net/http"
)

func heartbeat(w http.ResponseWriter, r *http.Request) {
    fmt.Println("Received a heartbeat from", r.RemoteAddr)
    fmt.Fprintln(w, "Hello agent, I heard you.")
}

func main() {
    http.HandleFunc("POST /heartbeat", heartbeat)
    fmt.Println("Listening on 127.0.0.1:8091")
    log.Fatal(http.ListenAndServe("127.0.0.1:8091", nil))
}
```

Run it. Leave the terminal open.

```powershell
go run server.go
```

| Read this line | What it does |
| --- | --- |
| `package main` and `func main()` | Mark this as a runnable program and tell Go where to start. |
| `import` | Brings in printing, error logging, and HTTP networking tools. |
| `http.HandleFunc("POST /heartbeat", heartbeat)` | Registers a rule. When a caller sends a POST message to this path, run the function named `heartbeat`. |
| `ListenAndServe(...)` | Waits for requests. `127.0.0.1` means this computer. `8091` is the port, a number that selects which program receives the request. `nil` uses the rules just registered. |
| `r *http.Request` | Gives the function the incoming request. `r.RemoteAddr` identifies the caller's network address for this connection. |
| `fmt.Println(...)` and `fmt.Fprintln(w, ...)` | The first writes to this terminal. The second writes to the reply that goes back to the agent. |
| `log.Fatal(...)` | Prints the error and exits if the listener fails, for instance when another program already uses port 8091. |

## Terminal B — make the program that calls

Open **another** PowerShell window.

```powershell
Set-Location "$HOME\deployflow-heartbeat-lab"
notepad agent.go
```

Paste this into `agent.go` and save it.

```go
package main

import (
    "fmt"
    "io"
    "log"
    "net/http"
    "time"
)

func main() {
    client := http.Client{Timeout: 5 * time.Second}
    reply, err := client.Post("http://127.0.0.1:8091/heartbeat", "text/plain", nil)
    if err != nil {
        log.Fatal(err)
    }
    defer reply.Body.Close()
    message, err := io.ReadAll(reply.Body)
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println(reply.Status)
    fmt.Print(string(message))
}
```

```powershell
go run agent.go
```

**Expected in A** — `Received a heartbeat from 127.0.0.1:...`. The final port number can change on every call.

**Expected in B**

```text
200 OK
Hello agent, I heard you.
```

| Read this line | What it does |
| --- | --- |
| `client := http.Client{...}` | Creates a caller and limits how long it waits. `:=` gives a new variable its first value. |
| `reply, err := client.Post(...)` | Sends one request to A. Go returns two things, a reply and an error. The last argument `nil` means an empty message body. |
| `if err != nil` | If something went wrong, print the reason and exit. An HTTP reply such as 404 still has a status you can read. |
| `defer reply.Body.Close()` | Arranges to close the reply when the function finishes. |
| `io.ReadAll` and `string(message)` | Read the small reply as bytes, then turn those bytes into text. |
| `fmt.Println(reply.Status)` | Shows the HTTP result. 200 means the server handled the request successfully. |

**Try two changes.** Run B again and watch a second line appear in A. Now press Ctrl+C in A and run B once more. A connection error means B could not reach a listener at that address. Restart A to recover. If A never starts, check that your editor saved `server.go` instead of `server.go.txt` and that port 8091 is free.

**Connect this to DeployFlow.** You just chose where to send a message, sent it, and saw the reply. The real agent adds a credential, includes machine information in the message, and repeats the call. In the next lesson you will start the API that remembers which machine called. [Start the real API and dashboard](02-start-deployflow.md)
