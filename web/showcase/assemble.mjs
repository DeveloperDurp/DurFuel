import { readFileSync } from "node:fs"
import { join } from "node:path"

const includePattern = /<!-- @include: ([^ ]+) -->/g

export const assembleShowcase = (showcaseRoot) => {
  const shell = readFileSync(join(showcaseRoot, "index.html"), "utf8")
  return shell.replace(includePattern, (_, partial) =>
    readFileSync(join(showcaseRoot, "partials", partial), "utf8").trimEnd(),
  )
}
