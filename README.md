# hrobot-go: A Go library for the Hetzner Robot Webservice

Package hrobot-go is a library for the Hetzner Robot Webservice.

The library’s documentation is available at [GoDoc](https://godoc.org/github.com/syself/hrobot-go),
the public API documentation is available at [robot.your-server.de](https://robot.your-server.de/doc/webservice/en.html).

## Infos about fork

This fork is based on the repo of nl2go. The original repo implemented the important parts of Hetzner Robot API, but has not been updated since 2019. This work has the goal to keep up with API changes on Hetzner side and to implement additional functions that Hetzner Robot offers.

Contributions and feature requests are very welcome!

## Example

```go
package main

import (
    "context"
    "fmt"
    "log"
    "time"

    client "github.com/syself/hrobot-go"
)

func main() {
    robotClient := client.NewClient("user", "pass", client.WithTimeout(10*time.Second))

    ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
    defer cancel()

    servers, err := robotClient.ServerGetList(ctx)
    if err != nil {
        log.Fatalf("error while retrieving server list: %s\n", err)
    }

    fmt.Println(servers)
}
```

Every method that calls the webservice takes a `context.Context` as its first argument. The call
stops when the context ends.

`NewClient` takes these options:

| Option | Default | What it sets |
|---|---|---|
| `WithBaseURL(url)` | `https://robot-ws.your-server.de` | the address of the webservice, for example a test server |
| `WithHTTPClient(c)` | a new `http.Client` | the HTTP client, for example with your own transport for instrumentation |
| `WithTimeout(d)` | no limit | the time limit of one call |
| `WithUserAgent(ua)` | `hrobot-client/<version>` | the User-Agent header |

Each client keeps its own settings, so several clients with different logins and addresses can be
used in one program.

### Upgrade from v0.2

Version 0.3 adds a `context.Context` as the first argument to every method that calls the
webservice, for example `ServerGetList(ctx)` instead of `ServerGetList()`. `NewBasicAuthClient`
and `NewBasicAuthClientWithCustomHttpClient` still work and are the same as `NewClient` with the
matching options.

## Releasing

Update version number in `client.go`

```sh
make test

export RELEASE_TAG=vX.Y.Z

git tag -a ${RELEASE_TAG} -m ${RELEASE_TAG}

git push origin $RELEASE_TAG
```
