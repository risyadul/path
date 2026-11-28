import { readFile, rm } from "node:fs/promises"
import { gzipSync } from "node:zlib"

const budgetBytes = 150_000
const output = new URL("../dist/", import.meta.url)
const manifestPath = new URL(".vite/manifest.json", output)

/** @type {Record<string, { file: string, isEntry?: boolean, imports?: string[] }>} */
const manifest = JSON.parse(await readFile(manifestPath, "utf8"))
const entry = "index.html"

if (!manifest[entry]?.isEntry) {
  throw new Error("Dashboard entry is missing from the Vite manifest")
}

/** @type {Set<string>} */
const visited = new Set()
/** @type {Set<string>} */
const initialJavaScript = new Set()

/** @param {string} key */
function collectStaticImports(key) {
  if (visited.has(key)) return
  visited.add(key)

  const chunk = manifest[key]
  if (!chunk) throw new Error(`Missing Vite manifest chunk: ${key}`)

  if (/\.(?:m?js)$/.test(chunk.file)) initialJavaScript.add(chunk.file)

  for (const importedKey of chunk.imports ?? []) {
    collectStaticImports(importedKey)
  }
}

collectStaticImports(entry)

if (initialJavaScript.size === 0) {
  throw new Error("Vite manifest contains no initial dashboard JavaScript")
}

const fileSizes = await Promise.all(
  [...initialJavaScript].map(
    async (file) => gzipSync(await readFile(new URL(file, output))).length,
  ),
)
const total = fileSizes.reduce((sum, bytes) => sum + bytes, 0)
const report = `Initial JavaScript: ${total.toLocaleString("en-US")} bytes gzip across ${initialJavaScript.size} chunk(s) (limit ${budgetBytes.toLocaleString("en-US")} bytes)`

if (total > budgetBytes) {
  console.error(report)
  process.exitCode = 1
} else {
  console.log(report)
}

await rm(new URL(".vite/", output), { recursive: true, force: true })
