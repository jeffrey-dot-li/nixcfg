// Fails the build when node_modules lacks files that the npm tarballs contain,
// or holds them empty. npm once reported success with files missing, and Nix
// then kept the broken package as valid. Reads the tarballs from the offline
// npm cache. Contents are not compared: fixup rewrites script interpreters.
//
// Usage: node check-node-modules.mjs <package dir> <npmDeps>
import fs from "node:fs";
import path from "node:path";
import zlib from "node:zlib";

const [root, npmDeps] = process.argv.slice(2);
const { packages } = JSON.parse(fs.readFileSync(path.join(root, "package-lock.json"), "utf8"));

function* files(tar) {
  let longName;
  for (let at = 0; at + 512 <= tar.length && tar[at] !== 0; ) {
    const field = (offset, length) =>
      tar.toString("utf8", at + offset, at + offset + length).replace(/\0.*$/s, "");
    const size = parseInt(field(124, 12).trim(), 8) || 0;
    const type = field(156, 1);
    const body = tar.subarray(at + 512, at + 512 + size);
    const prefix = field(257, 5) === "ustar" ? field(345, 155) : "";
    const name = longName ?? (prefix ? `${prefix}/${field(0, 100)}` : field(0, 100));
    at += 512 + Math.ceil(size / 512) * 512;
    if (type === "x") {
      longName = /\d+ path=(.*)\n/.exec(body.toString())?.[1];
    } else if (type === "L") {
      longName = body.toString().replace(/\0.*$/s, "");
    } else if (type !== "g") {
      longName = undefined;
      if (type === "0" || type === "") yield { name: name.split("/").slice(1).join("/"), size };
    }
  }
}

const problems = [];
let checked = 0;
for (const [dir, { integrity }] of Object.entries(packages)) {
  // Optional packages for other platforms are not installed.
  if (!dir || !integrity || !fs.existsSync(path.join(root, dir))) continue;
  const [algorithm, digest] = integrity.split(" ")[0].split(/-(.*)/s);
  const hex = Buffer.from(digest, "base64").toString("hex");
  const tarball = path.join(
    npmDeps, "_cacache/content-v2", algorithm, hex.slice(0, 2), hex.slice(2, 4), hex.slice(4),
  );
  for (const { name, size } of files(zlib.gunzipSync(fs.readFileSync(tarball)))) {
    const stat = fs.statSync(path.join(root, dir, name), { throwIfNoEntry: false });
    if (!stat) problems.push(`missing: ${dir}/${name}`);
    else if (size > 0 && stat.size === 0) problems.push(`empty: ${dir}/${name}`);
  }
  checked++;
}

if (problems.length > 0) {
  console.error(`node_modules is incomplete (${problems.length} files):`);
  console.error(problems.slice(0, 20).join("\n"));
  process.exit(1);
}
console.log(`node_modules is complete (${checked} packages)`);
