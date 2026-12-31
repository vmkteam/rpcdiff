# rpcdiff

[![CI](https://github.com/vmkteam/rpcdiff/actions/workflows/ci.yml/badge.svg)](https://github.com/vmkteam/rpcdiff/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

Compares two [OpenRPC](https://open-rpc.org) schemas and tells which changes break clients that
were built for the old one. Made for schemas of [zenrpc](https://github.com/vmkteam/zenrpc).

## Install

```sh
go install github.com/vmkteam/rpcdiff@latest
```

Binaries are on the [releases](https://github.com/vmkteam/rpcdiff/releases) page.

## Usage

```sh
rpcdiff --old https://example.com/rpc/openrpc.json --new openrpc.json
```

```
New schema has breaking changes: 2 breaking, 1 dangerous, 4 non-breaking

Breaking changes:
- loans.Create: added required arg readerId
- Book: removed required field shelf
    in responses: books.Add, books.Get, books.List

Dangerous changes:
- Author: now optional: name
    in responses: books.Add, books.Get, books.List

Non-breaking changes:
- added method: readers.Get
- error 429 added "too many requests": books.Get, books.List
- added model: Reader
```

| Flag | |
|---|---|
| `-o`, `--old` | path or URL of the old schema |
| `-n`, `--new` | path or URL of the new schema |
| `--markdown` | print the report as Markdown, for chats |
| `--json` | print the report as JSON, for scripts |
| `--compare-meta` | compare `info` and `servers` too |

The exit code is 0 when the schemas were compared, whatever the changes are, and 1 when they
were not: a schema is not available or it is not an OpenRPC document. The error goes to stderr.

## Levels

A client sends requests and reads responses, so one change of a model may be safe in one
direction and break clients in the other. A model that goes both ways gets the worst level.

| Change | In requests | In responses |
|---|---|---|
| Method removed | breaking | breaking |
| Response added to a method that had none | | non-breaking |
| Required argument or field added | breaking | non-breaking |
| Optional argument or field added | non-breaking | non-breaking |
| Required field removed | non-breaking | breaking |
| Optional field removed | non-breaking | dangerous |
| Became required | breaking | non-breaking |
| Became optional | non-breaking | dangerous |
| Wider type: `integer` → `number`, `string` → `string` or `null` | non-breaking | breaking |
| Narrower type: `number` → `integer`, `string` or `null` → `string` | breaking | non-breaking |
| Another type | breaking | breaking |
| Value added to an enum | non-breaking | dangerous |
| Value removed from an enum | breaking | non-breaking |

- When a method takes or returns another model, the models are compared by their fields: a new
  name of the same model breaks nothing.
- Only methods that are in both schemas count: a new method has no old clients.
- Any change of `oneOf`, `anyOf`, `allOf`, `not`, `const` and of a list of `items` is dangerous:
  they are not analyzed.
- Another order of arguments is breaking for a `by-position` method and dangerous for `either`,
  the default of OpenRPC. It does not matter for `by-name`.
- Another `paramStructure` is breaking, from `either` it is dangerous, to `either` it is safe.
- Errors, descriptions, `deprecated` and other JSON Schema keywords are non-breaking.
- Tags, examples, links and `externalDocs` are not compared.

## Scripts

The text is for people: it may change, and long lists and values are cut. Scripts should read
`--json`, it has everything:

```json
{
  "level": "breaking",
  "breaking": 1,
  "dangerous": 0,
  "nonBreaking": 0,
  "changes": [
    {
      "level": "breaking",
      "action": "removed",
      "object": "field",
      "model": "Book",
      "name": "shelf",
      "required": true,
      "old": "string",
      "responses": ["books.Add", "books.Get", "books.List"]
    }
  ]
}
```

`level` is `none`, `non-breaking`, `dangerous` or `breaking`. For example, fail a job when a
change may touch clients:

```sh
rpcdiff -o old.json -n new.json --json > diff.json
jq -e '.breaking + .dangerous == 0' diff.json
```

## Chats

`--markdown` prints the same report for Mattermost, Slack and other chats that render Markdown.
Names and values are in code spans, so a chat does not look for markup and mentions in them. The
report fits into one message: when there is too much, the least important lines are left out.

Mattermost, an incoming webhook:

```sh
DIFF=$(rpcdiff -o "$OLD_SCHEMA" -n "$NEW_SCHEMA" --markdown)
jq -n --arg diff "$DIFF" '{text: $diff}' |
  curl -sf -H 'Content-Type: application/json' -d @- "$WEBHOOK_URL"
```

Slack has a markup of its own in `text`, Markdown goes to a block:

```sh
jq -n --arg diff "$DIFF" '{text: "API changes", blocks: [{type: "markdown", text: $diff}]}' |
  curl -sf -H 'Content-Type: application/json' -d @- "$WEBHOOK_URL"
```

## Development

```sh
make tools   # install golangci-lint
make fmt lint test
make golden  # rewrite the expected reports in pkg/diff/testdata
```
