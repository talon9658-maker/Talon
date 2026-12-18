import { cp, mkdir, rm } from "node:fs/promises";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

const root = dirname(fileURLToPath(import.meta.url));
const output = join(root, "..", "out");
const embedded = join(root, "..", "dist");

await rm(embedded, { recursive: true, force: true });
await mkdir(embedded, { recursive: true });
await cp(output, embedded, { recursive: true });
