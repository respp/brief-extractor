# brief-extractor

A small Go service that turns a campaign brief (plain text) into structured
JSON with the Gemini API, without sending personal data to the model.

For each brief it:

1. stores the original file (Google Drive, or a local folder when there is no token);
2. replaces emails, phone numbers, Chilean RUTs and card numbers with
   placeholders like `[EMAIL_1]`;
3. asks Gemini for JSON that matches a fixed schema (`responseSchema`);
4. checks the answer (strict JSON decode, real dates, date order, positive
   budget, ISO 4217 currency, no copied placeholders);
5. if the check fails, asks again with the error in the prompt (3 tries max).

It only uses the Go standard library. Gemini and Drive are called over their
REST APIs with `net/http`, and the tests point them at `httptest` servers, so
everything runs with no keys.

This is a portfolio project. It is small on purpose; see [limits](#limits).

## Code map

| Path | What it does |
|---|---|
| `internal/redact` | Regex rules for personal data, numbered placeholders |
| `internal/brief` | The `Brief` type, its JSON schema and `Validate` |
| `internal/gemini` | `generateContent` client with structured output |
| `internal/drive` | Drive v3 multipart upload, plus a local-folder stand-in |
| `internal/extract` | The pipeline: store, redact, ask, check, retry |
| `internal/server` | `POST /briefs`, `GET /briefs/{id}`, `GET /healthz` |
| `cmd/brief-extractor` | Config from env vars, graceful shutdown |

## Run it

Go 1.23 or newer.

```sh
go run ./cmd/brief-extractor
```

With no env vars it listens on `127.0.0.1:8080`, keeps originals in
`data/files/`, and uses a canned demo model that always returns the same brief
(it logs a warning). To use the real APIs:

| Variable | Default | |
|---|---|---|
| `GEMINI_API_KEY` | (demo model) | Sent in the `x-goog-api-key` header |
| `GEMINI_MODEL` | `gemini-1.5-flash` | |
| `DRIVE_ACCESS_TOKEN` | (local folder) | OAuth access token with a Drive scope |
| `DRIVE_FOLDER_ID` | (root) | Parent folder for uploads |
| `ADDR` | `127.0.0.1:8080` | |

```sh
curl -s -X POST -H 'Content-Type: text/plain' \
  --data-binary @examples/brief.txt localhost:8080/briefs
```

`multipart/form-data` with a `file` field works too. Answers: `201` with the
record, `422` if the model never returned a valid brief or was blocked, `502`
if Gemini answered 429/5xx on every try.

## Tests

```sh
gofmt -l . && go vet ./... && go test -race ./...
```

What they cover:

- redaction: each kind, same value gets the same placeholder, ISO dates and
  budgets are not taken for phone numbers;
- the prompt that reaches the model never contains the original email, phone
  or RUT, while the file stored in Drive is the untouched original;
- retry: the second prompt carries the validation error; bad output fails
  after 3 tries; a 429 is retried, a safety block is not;
- the Gemini client sends the schema and the key in a header (not `?key=`);
- the Drive client builds a valid `multipart/related` upload;
- the HTTP API end to end against a fake Gemini server.

CI runs the same three commands on every push.

## Design decisions

- **Redact before, not after.** The model doesn't need names or emails to read
  dates, budgets and channels. Placeholders are numbered per value so
  "the owner" stays one person across the text.
- **Schema in the request and checks after.** `responseSchema` gets the shape
  right; it can't tell that `2024-02-30` is not a date or that the campaign
  ends before it starts. `Validate` does.
- **Retry with the error, not blindly.** The same prompt usually gives the
  same mistake. Sending the error back is cheap and specific.
- **Interfaces at the edges.** `Model` and `Attachments` are one-method
  interfaces, so tests and local runs swap them without a mocking framework.

## Limits

Records live in memory (no database yet: Cloud Spanner was the plan and is not
done), redaction is regex-only (no names, no addresses), only plain-text briefs
(no PDF or Docs export), and Drive auth is a static token, not a service account.

## License

MIT
