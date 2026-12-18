import { copyFile, mkdir, readdir } from "node:fs/promises"
import { svgs } from "@web3icons/core"
import sharp from "sharp"

const branded = svgs.tokens.branded
const legacy = "node_modules/cryptocurrency-icons/128/color"
await mkdir("dist/asset-logos", { recursive: true })

for (const [symbol, icon] of Object.entries(branded)) {
  if (!/^[a-z0-9]+$/.test(symbol)) continue
  await sharp(Buffer.from(icon.default), { density: 384 })
    .resize(128, 128, { fit: "contain", background: "transparent" })
    .png()
    .toFile("dist/asset-logos/web3icons-" + symbol + ".png")
}

for (const file of await readdir(legacy)) {
  if (!/^[a-z0-9]+\.png$/.test(file) || Object.hasOwn(branded, file.slice(0, -4))) continue
  await copyFile(legacy + "/" + file, "dist/asset-logos/cryptocurrency-icons-" + file)
}
