#!/usr/bin/env node
import { readFile } from "node:fs/promises"
import { createServer } from "node:http"
import { extname, join, normalize } from "node:path"

const root = join(import.meta.dirname, "..", "..", "web", "dist")
const indexFile = (await readFile(join(root, "manifest.json"), "utf8")).match(
  /"index":\s*\{\s*"file":\s*"([^"]+)/,
)?.[1]
if (!indexFile) throw new Error("built asset manifest has no index file")
const mime = {
  ".html": "text/html; charset=utf-8",
  ".css": "text/css",
  ".js": "text/javascript",
  ".woff2": "font/woff2",
  ".json": "application/json",
}
const server = createServer((request, response) => {
  const url = new URL(request.url ?? "/", "http://127.0.0.1")
  if (url.pathname === "/favicon.ico") return void response.writeHead(204).end()
  const path = normalize(join(root, url.pathname === "/" ? indexFile : url.pathname))
  if (!path.startsWith(root)) return void response.writeHead(403).end()
  readFile(path)
    .then((body) =>
      response
        .writeHead(200, { "content-type": mime[extname(path)] ?? "application/octet-stream" })
        .end(body),
    )
    .catch(() => response.writeHead(404).end())
})
const port = Number(process.env["SHOWCASE_PORT"] ?? "4173")
server.listen(port, "127.0.0.1")
