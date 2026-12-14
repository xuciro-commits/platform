import { createReadStream, statSync } from "node:fs";
import { extname, resolve, sep } from "node:path";

const PUBLIC_MIMES = {
  ".svg": "image/svg+xml",
  ".png": "image/png",
  ".jpg": "image/jpeg",
  ".jpeg": "image/jpeg",
  ".webp": "image/webp",
  ".gif": "image/gif",
  ".ico": "image/x-icon",
  ".json": "application/json; charset=utf-8",
  ".txt": "text/plain; charset=utf-8",
  ".pdf": "application/pdf",
};

export function livePublicAssets() {
  return {
    name: "platform-live-public-assets",
    apply: "serve",
    configureServer(server) {
      const publicRoot = server.config.publicDir ? resolve(server.config.publicDir) : "";
      if (!publicRoot) return;
      server.middlewares.use((req, res, next) => {
        if ((req.method !== "GET" && req.method !== "HEAD") || !req.url || !req.url.startsWith("/")) {
          next();
          return;
        }
        const rawPath = req.url.split("?")[0].split("#")[0];
        const mime = PUBLIC_MIMES[extname(rawPath).toLowerCase()];
        if (!mime) {
          next();
          return;
        }
        let decoded = rawPath;
        try {
          decoded = decodeURIComponent(rawPath);
        } catch {
          next();
          return;
        }
        const candidate = resolve(publicRoot, "." + decoded);
        if (!candidate.startsWith(publicRoot + sep)) {
          next();
          return;
        }
        try {
          const st = statSync(candidate, { throwIfNoEntry: false });
          if (!st || !st.isFile()) {
            next();
            return;
          }
          res.statusCode = 200;
          res.setHeader("Content-Type", mime);
          res.setHeader("Content-Length", String(st.size));
          res.setHeader("Cache-Control", "no-cache");
          if (req.method === "HEAD") {
            res.end();
            return;
          }
          createReadStream(candidate).pipe(res);
        } catch {
          next();
        }
      });
    },
  };
}
