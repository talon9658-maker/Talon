#!/usr/bin/env node
// Staged-file checks for the local pre-commit hook:
// - Frontend JS/TS files under web/: ESLint (--max-warnings=0)
// - Go files: gofmt check and `go test` for the touched packages
import { spawnSync } from "node:child_process"
import { existsSync } from "node:fs"
import path from "node:path"
import process from "node:process"
import { fileURLToPath } from "node:url"

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..")

function run(command, args, options = {}) {
  return spawnSync(command, args, { cwd: root, ...options })
}

const staged = run("git", ["diff", "--cached", "--name-only", "--diff-filter=ACMR", "-z"], {
  encoding: "utf8",
})
if (staged.status !== 0) {
  console.error(staged.stderr || "git diff --cached failed")
  process.exit(staged.status ?? 1)
}

const files = staged.stdout
  .split("\0")
  .filter(Boolean)
  .map((file) => file.replaceAll("\\", "/"))

let failed = false

// Frontend staged files -> ESLint (no --fix)
const lintable = /\.(?:[cm]?[jt]sx?)$/
const ignoredFrontend = [
  /^web\/(?:\.next|out|build|dist|node_modules)\//,
  /^web\/next-env\.d\.ts$/,
  /^web\/src\/components\/ui\/globe\.tsx$/,
  /^web\/src\/components\/globe-demo\.tsx$/,
  /^web\/playwright-report\//,
  /^web\/test-results\//,
]
const frontendFiles = files.filter(
  (file) =>
    file.startsWith("web/") &&
    lintable.test(file) &&
    !ignoredFrontend.some((pattern) => pattern.test(file)),
)

if (frontendFiles.length > 0) {
  const webDir = path.join(root, "web")
  const eslintBin = path.join(webDir, "node_modules", "eslint", "bin", "eslint.js")
  if (!existsSync(eslintBin)) {
    console.error("ESLint is not installed. Run: pnpm --dir web install")
    process.exit(1)
  }
  console.log(`\n[pre-commit] ESLint: ${frontendFiles.length} file(s)`)
  const result = run(
    process.execPath,
    [
      eslintBin,
      "--max-warnings=0",
      ...frontendFiles.map((file) => file.slice("web/".length)),
    ],
    { cwd: webDir, stdio: "inherit" },
  )
  if (result.status !== 0) failed = true
}

// Go staged files -> gofmt check + related package tests
const goFiles = files.filter((file) => file.endsWith(".go"))
const goModChanged = files.includes("go.mod") || files.includes("go.sum")

if (goFiles.length > 0 || goModChanged) {
  if (goFiles.length > 0) {
    console.log(`\n[pre-commit] gofmt: ${goFiles.length} file(s)`)
    const fmt = run("gofmt", ["-l", ...goFiles], { encoding: "utf8" })
    if (fmt.status !== 0) {
      console.error(fmt.stderr || "gofmt failed")
      failed = true
    } else if (fmt.stdout.trim()) {
      console.error("gofmt required for:\n" + fmt.stdout.trimEnd())
      failed = true
    }
  }

  const packageDirs = [...new Set(goFiles.map((file) => path.posix.dirname(file)))].map((dir) =>
    dir === "." ? "." : `./${dir}`,
  )
  const targets = goModChanged ? ["./..."] : packageDirs
  console.log(`\n[pre-commit] go test: ${targets.join(" ")}`)
  const result = run("go", ["test", "-count=1", ...targets], { stdio: "inherit" })
  if (result.status !== 0) failed = true
}

if (failed) {
  console.error(
    "\n[pre-commit] checks failed. Fix issues, re-stage, and commit again (or use `git commit --no-verify` to skip).",
  )
  process.exit(1)
}
