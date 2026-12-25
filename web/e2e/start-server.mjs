// Starts an isolated TALON server for Playwright: builds the Go binary from
// the current source (which embeds web/dist) and runs it offline with a
// throwaway data directory.
import { spawn, spawnSync } from "node:child_process"
import { existsSync, mkdtempSync, rmSync } from "node:fs"
import os from "node:os"
import path from "node:path"
import process from "node:process"
import { fileURLToPath } from "node:url"

const webDir = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..")
const repoRoot = path.dirname(webDir)
const port = Number(process.env.TALON_E2E_PORT ?? 18770)

if (!existsSync(path.join(webDir, "dist", "index.html"))) {
  console.error("web/dist is missing. Run `pnpm --dir web build` first.")
  process.exit(1)
}

const workspace = mkdtempSync(path.join(os.tmpdir(), "talon-e2e-"))
const dataDir = path.join(workspace, "data")
const binary = path.join(workspace, process.platform === "win32" ? "talon-e2e.exe" : "talon-e2e")

const build = spawnSync(
  "go",
  [
    "build",
    "-trimpath",
    "-ldflags",
    "-s -w -X talon/internal/app.version=e2e",
    "-o",
    binary,
    "./cmd/talon",
  ],
  { cwd: repoRoot, stdio: "inherit" },
)
if (build.status !== 0) {
  rmSync(workspace, { recursive: true, force: true })
  process.exit(build.status ?? 1)
}

const child = spawn(
  binary,
  ["-listen", `127.0.0.1:${port}`, "-offline", "-data-dir", dataDir],
  { cwd: repoRoot, stdio: "inherit" },
)

let cleaned = false
let shuttingDown = false

function cleanup() {
  if (cleaned) return
  cleaned = true
  try {
    rmSync(workspace, { recursive: true, force: true })
  } catch {
    // Best effort cleanup; the OS temp directory is disposable.
  }
}

function shutdown(signal) {
  if (shuttingDown) return
  shuttingDown = true
  if (child.exitCode === null && !child.killed) child.kill(signal)
  setTimeout(() => {
    cleanup()
    process.exit(0)
  }, 500).unref()
}

process.on("SIGINT", () => shutdown("SIGINT"))
process.on("SIGTERM", () => shutdown("SIGTERM"))

child.on("exit", (code) => {
  if (shuttingDown) return
  cleanup()
  process.exit(code ?? 0)
})
child.on("error", (error) => {
  console.error(error)
  cleanup()
  process.exit(1)
})
