#!/usr/bin/env node
"use strict";

const { spawnSync } = require("child_process");
const fs = require("fs");
const path = require("path");

const PLATFORMS = {
  "linux-x64": { pkg: "ember-db-linux-x64", bin: "bin/ember" },
  "linux-arm64": { pkg: "ember-db-linux-arm64", bin: "bin/ember" },
  "darwin-x64": { pkg: "ember-db-darwin-x64", bin: "bin/ember" },
  "darwin-arm64": { pkg: "ember-db-darwin-arm64", bin: "bin/ember" },
  "win32-x64": { pkg: "ember-db-win32-x64", bin: "bin/ember.exe" },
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
      `Ember binary not found for ${key}. Try reinstalling ember-db or running 'node install.js'.`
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
