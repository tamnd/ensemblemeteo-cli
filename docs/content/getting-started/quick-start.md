---
title: "Quick start"
description: "Fetch your first record with ensemblemeteo."
weight: 30
---

Once `ensemblemeteo` is on your `PATH`, fetch a page. The argument is the path
of the page on ensemblemeteo.com (everything after the host), or a full URL:

```bash
ensemblemeteo page <path>
```

By default you get an aligned table. Ask for JSON when you want to pipe it:

```bash
$ ensemblemeteo page <path> -o json
[
  {
    "id": "<path>",
    "url": "https://ensemblemeteo.com/<path>",
    "title": "<path>",
    "body": "..."
  }
]
```

## Shape the output

The same flags work on every command:

```bash
ensemblemeteo page <path> --fields id,url        # keep only these columns
ensemblemeteo page <path> --template '{{.Body}}' # just the body text
ensemblemeteo page <path> -o jsonl | jq .url     # one object per line, into jq
```

`-o` takes `table`, `json`, `jsonl`, `csv`, `tsv`, `url`, or `raw`. Left to
`auto`, it prints a table to a terminal and JSONL into a pipe, so the same
command reads well by hand and parses cleanly downstream. See
[output formats](/reference/output/) for the full contract.

## Follow the links

`links` lists the pages a page links to, and each one is a path you can fetch in
turn:

```bash
ensemblemeteo links <path> -n 10                 # the first ten links
ensemblemeteo links <path> -o url                # just the URLs
ensemblemeteo links <path> -o url | head -3 | xargs -n1 ensemblemeteo page
```

## Serve it instead

The same operations are available over HTTP and to agents over MCP:

```bash
ensemblemeteo serve --addr :7777 &
curl -s 'localhost:7777/v1/page/<path>'          # NDJSON, one record per line
ensemblemeteo mcp                                # MCP over stdio: page, links
```

## What to build next

This scaffold ships one example type, `page`, wired end to end so the whole
chain works today. To make it really about ensemblemeteo, model the records you
care about in `ensemblemeteo/` and declare their operations in
`ensemblemeteo/domain.go`. Each one you add shows up as a command here, a route
under `serve`, and a tool under `mcp`, with no extra wiring. The
[guides](/guides/) cover the common jobs.
