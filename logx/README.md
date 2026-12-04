# logx

Makes `log/slog` and the standard `log` package write JSON that Cloud Run and
Cloud Logging read with the right severity. INFRA-843.

## Why

Cloud Run reads a JSON log line's severity only from `severity` and its text
from `message`. A plain `log.Printf` line, or `slog`'s default `level`/`msg`
keys, is stored as severity `DEFAULT`, so log-based alerts on `ERROR` miss it.

## Use

```go
import "github.com/sambatechno/svclib/logx"

func main() {
    logx.SetDefault() // first line of main
    ...
}
```

After `SetDefault`:

| Call | `severity` |
|---|---|
| `slog.Error` | `ERROR` |
| `slog.Warn` | `WARNING` (Cloud Logging's spelling of WARN) |
| `slog.Info`, `log.Printf`, `log.Println` | `INFO` |
| `slog.Debug` | dropped (the default level is INFO) |
| `logx.Fatal`, `Fatalf`, `Fatalln` | `ERROR`, then exit 1 |
| `logx.FatalIf(err, msg)` | `ERROR` `"<msg>: <err>"` and exit 1 when `err != nil` |

Do not keep `log.Fatal*`: after `SetDefault` its line is `INFO`.

## Output

```json
{"time":"2026-12-04T10:00:00Z","severity":"WARNING","message":"customer not found","tenant":"t-1"}
```

- Only the top-level `level` and `msg` keys are renamed. Keys inside groups,
  and a caller's own `level` field, are kept.
- Levels between the named ones round down (`INFO+2` is `INFO`).

## Tests

```go
var buf bytes.Buffer
t.Cleanup(logx.Redirect(&buf)) // restores slog, the log writer and its flags
```

`slog.SetDefault(prev)` alone is not enough: it leaves the standard `log`
package writing into the test's buffer.

## Moving a service over

Services that have a local copy (`project/utils/logx`, `pos-integration-service/pkg/logx`)
change the import to `github.com/sambatechno/svclib/logx` and delete the copy.
The API is a superset of every copy, so call sites do not change.
