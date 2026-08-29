# smry Go SDK

Official Go client for the credential-free [smry Public Reader](https://r.smry.ai).
It covers structured reads, bounded batch operations, durable asynchronous jobs,
polling, and typed RFC 9457 API errors.

## Install

```sh
go get github.com/mrmps/smry-go@v0.1.0
```

## Read a public source

```go
package main

import (
    "context"
    "fmt"
    "log"

    smry "github.com/mrmps/smry-go"
)

func main() {
    article, err := smry.NewClient().Read(
        context.Background(),
        "https://example.com",
        nil,
    )
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println(article.Title, article.Blocks[0].Text)
}
```

For long-running reads, call `CreateReadJob`, then `WaitReadJob` with a context
deadline. The API itself is public and requires no key. See the canonical
[OpenAPI document](https://r.smry.ai/openapi.json) and
[developer guide](https://r.smry.ai/developers.md).

## Support and compatibility

- Go 1.24 or newer
- Standard library only
- Public Reader API v1
- Source and issues: <https://github.com/mrmps/smry-go>
- Product homepage: <https://r.smry.ai>

## License

MIT
