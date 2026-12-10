#!/usr/bin/env node
"use strict";

const { spawnSync } = require("child_process");
const fs = require("fs");
const path = require("path");

const PLATFORMS = {
  "linux-x64": { pkg: "neosql-ui-linux-x64", bin: "bin/neosql" },
  "linux-arm64": { pkg: "neosql-ui-linux-arm64", bin: "bin/neosql" },
  "darwin-x64": { pkg: "neosql-ui-darwin-x64", bin: "bin/neosql" },
  "darwin-arm64": { pkg: "neosql-ui-darwin-arm64", bin: "bin/neosql" },
  "win32-x64": { pkg: "neosql-ui-win32-x64", bin: "bin/neosql.exe" },
};

function resolveBinary() {
  const key = `${process.platform}-${process.arch}`;
  const target = PLATFORMS[key];
  if (!target) {
    console.error(`Unsupported platform: ${key}`);
    process.exit(1);
  }

  try {
    return require.resolve(`${target.pkg}/${target.bin}`);
  } catch {
    const fallback = path.join(__dirname, "..", "dist-bin", path.basename(target.bin));
    if (fs.existsSync(fallback)) {
      return fallback;
    }
    console.error(
      `NeoSQL binary not found for ${key}. Try reinstalling neosql-ui or running 'node install.js'.`
    );
    process.exit(1);
  }
}

const binPath = resolveBinary();
const res = spawnSync(binPath, process.argv.slice(2), { stdio: "inherit" });
if (res.error) {
  console.error(res.error);
  process.exit(1);
}
process.exit(res.status ?? 0);
