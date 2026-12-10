"use strict";

const fs = require("fs");
const path = require("path");
const https = require("https");
const { execFileSync } = require("child_process");

const pkg = require("./package.json");

const MAP = {
  "linux-x64": { pkg: "neosql-ui-linux-x64", bin: "neosql", os: "linux", arch: "amd64", ext: "tar.gz" },
  "linux-arm64": { pkg: "neosql-ui-linux-arm64", bin: "neosql", os: "linux", arch: "arm64", ext: "tar.gz" },
  "darwin-x64": { pkg: "neosql-ui-darwin-x64", bin: "neosql", os: "darwin", arch: "amd64", ext: "tar.gz" },
  "darwin-arm64": { pkg: "neosql-ui-darwin-arm64", bin: "neosql", os: "darwin", arch: "arm64", ext: "tar.gz" },
  "win32-x64": { pkg: "neosql-ui-win32-x64", bin: "neosql.exe", os: "windows", arch: "amd64", ext: "zip" },
};

const key = `${process.platform}-${process.arch}`;
const target = MAP[key];
if (!target) process.exit(0);

// Skip fallback download if optionalDependency already resolved
try {
  require.resolve(`${target.pkg}/bin/${target.bin}`);
  process.exit(0);
} catch {}

// Also skip if local repo override or already cached
const outDir = path.join(__dirname, "dist-bin");
const outBin = path.join(outDir, target.bin);
if (fs.existsSync(outBin)) process.exit(0);

const url = `https://github.com/Nirikshak01/neosql-ui/releases/download/v${pkg.version}/neosql_${pkg.version}_${target.os}_${target.arch}.${target.ext}`;

function download(u, dest, redirects = 0) {
  return new Promise((resolve, reject) => {
    if (redirects > 5) return reject(new Error("Too many redirects"));
    https
      .get(u, (res) => {
        if (res.statusCode >= 300 && res.statusCode < 400 && res.headers.location) {
          return resolve(download(res.headers.location, dest, redirects + 1));
        }
        if (res.statusCode !== 200) {
          return reject(new Error(`HTTP ${res.statusCode} downloading ${u}`));
        }
        const file = fs.createWriteStream(dest);
        res.pipe(file);
        file.on("finish", () => file.close(resolve));
      })
      .on("error", reject);
  });
}

(async () => {
  fs.mkdirSync(outDir, { recursive: true });
  const archive = path.join(outDir, `neosql.${target.ext}`);
  try {
    await download(url, archive);
    if (target.ext === "tar.gz") {
      execFileSync("tar", ["-xzf", archive, "-C", outDir, target.bin]);
    } else {
      execFileSync("powershell", [
        "-NoProfile",
        "-Command",
        `Expand-Archive -Path '${archive}' -DestinationPath '${outDir}' -Force`,
      ]);
    }
    fs.chmodSync(outBin, 0o755);
    fs.unlinkSync(archive);
  } catch (err) {
    console.warn(`neosql-ui: fallback download skipped (${err.message})`);
  }
})();
