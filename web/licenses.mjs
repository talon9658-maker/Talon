import { readFileSync, readdirSync, writeFileSync } from "node:fs"
import { join } from "node:path"

const output = readFileSync(0, "utf8")
const sections = ["# TALON web dependencies", readFileSync("LICENSE", "utf8")]
for (const [license, packages] of Object.entries(JSON.parse(output))) {
  for (const pkg of packages) {
    sections.push("## " + pkg.name + " " + pkg.versions.join(", ") + " (" + license + ")")
    const dir = pkg.paths[0]
    const file = readdirSync(dir).find(name => /^licen[cs]e(\.(txt|md))?$/i.test(name))
    if (file) sections.push(readFileSync(join(dir, file), "utf8"))
  }
}
writeFileSync("dist/third-party-web.md", sections.join("\n\n"))
