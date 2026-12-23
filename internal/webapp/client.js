// client.js connects the Blueline editor, compiled to WebAssembly, to the
// blueline-cli serve that sent it. It must load before wasm_exec.js, which
// keeps a filesystem it finds in place of its own that fails every call.
//
// Go calls the filesystem from the editor's event handlers on the browser's
// main thread and waits there, so every request is synchronous: an
// asynchronous one could never finish while Go waits for it.
(() => {
  "use strict";

  const decoder = new TextDecoder();
  let session = "";

  // The numbers of files' flags and modes, as the server reads them. start
  // fills them in before Go reads them as fs.constants.
  const O = {};
  // The names of the request headers; start fills them in.
  const H = {};

  function lost() {
    if (document.getElementById("blueline-lost")) return;
    const p = document.createElement("div");
    p.id = "blueline-lost";
    p.textContent = "Blueline lost its connection to the server, so changes can't be saved. Reload the page to continue.";
    document.body.append(p);
  }

  // request posts one call and returns its result and the bytes after it.
  // The reply is a 4-byte length, the result as JSON, then the bytes.
  function request(url, args, body) {
    const xhr = new XMLHttpRequest();
    xhr.open("POST", url, false);
    // Synchronous requests cannot ask for an ArrayBuffer: this charset keeps
    // each byte as one character.
    xhr.overrideMimeType("text/plain; charset=x-user-defined");
    xhr.setRequestHeader(H.session, session);
    xhr.setRequestHeader(H.args, encodeURIComponent(JSON.stringify(args)));
    try {
      xhr.send(body ?? null);
    } catch (e) {
      console.error("blueline:", url, e);
      return { result: { error: "EIO" }, data: new Uint8Array() };
    }
    if (xhr.status === 410) {
      lost();
      return { result: { error: "EIO" }, data: new Uint8Array() };
    }
    if (xhr.status !== 200) {
      console.error("blueline:", url, xhr.status, xhr.responseText);
      return { result: { error: "EIO" }, data: new Uint8Array() };
    }
    const text = xhr.responseText;
    const bytes = new Uint8Array(text.length);
    for (let i = 0; i < text.length; i++) bytes[i] = text.charCodeAt(i) & 0xff;
    const n = new DataView(bytes.buffer).getUint32(0);
    return { result: JSON.parse(decoder.decode(bytes.subarray(4, 4 + n))), data: bytes.subarray(4 + n) };
  }

  function fsError(code) {
    const err = new Error(code);
    err.code = code;
    return err;
  }

  function statOf(st) {
    return { ...st, isDirectory: () => (st.mode & O.S_IFMT) === O.S_IFDIR };
  }

  function op(name, args, body) {
    return request("api/fs/" + name, args, body);
  }

  // simple runs a call whose result is only success or an error code.
  function simple(name, args, cb) {
    const { result } = op(name, args);
    cb(result.error ? fsError(result.error) : null);
  }

  // Open files keep their contents here and write them back whole when they
  // are flushed or closed, which the server does atomically.
  const files = new Map();
  let nextFD = 100;
  let consoleLine = "";

  function flush(f) {
    if (!f.dirty) return null;
    const { result } = op("write", { path: f.path, mode: f.stat.mode & 0o7777 }, f.data.subarray(0, f.size));
    if (result.error) return fsError(result.error);
    f.dirty = false;
    f.stat = result.stat;
    return null;
  }

  function grow(f, size) {
    if (size <= f.data.length) return;
    const data = new Uint8Array(Math.max(size, f.data.length * 2, 4096));
    data.set(f.data.subarray(0, f.size));
    f.data = data;
  }

  globalThis.fs = {
    constants: O,
    writeSync(fd, buf) {
      consoleLine += decoder.decode(buf);
      const nl = consoleLine.lastIndexOf("\n");
      if (nl !== -1) {
        (fd === 2 ? console.warn : console.log)(consoleLine.substring(0, nl));
        consoleLine = consoleLine.substring(nl + 1);
      }
      return buf.length;
    },
    open(path, flags, mode, cb) {
      const { result, data } = op("open", { path, flags, mode });
      if (result.error) return cb(fsError(result.error));
      const writable = (flags & (O.O_WRONLY | O.O_RDWR)) !== 0;
      const fd = nextFD++;
      files.set(fd, {
        path, flags, writable, stat: result.stat,
        dir: (result.stat.mode & O.S_IFMT) === O.S_IFDIR,
        data: data.slice(), size: data.length, pos: 0,
        // Truncating takes effect when the file is written back.
        dirty: writable && (flags & O.O_TRUNC) !== 0,
      });
      cb(null, fd);
    },
    close(fd, cb) {
      const f = files.get(fd);
      if (!f) return cb(fsError("EBADF"));
      files.delete(fd);
      cb(flush(f));
    },
    fsync(fd, cb) {
      const f = files.get(fd);
      cb(f ? flush(f) : null);
    },
    read(fd, buf, offset, length, position, cb) {
      const f = files.get(fd);
      if (!f) return cb(fsError("EBADF"));
      if (f.dir) return cb(fsError("EISDIR"));
      const at = position ?? f.pos;
      const n = Math.max(0, Math.min(length, f.size - at));
      buf.set(f.data.subarray(at, at + n), offset);
      if (position == null) f.pos = at + n;
      cb(null, n);
    },
    write(fd, buf, offset, length, position, cb) {
      if (fd === 1 || fd === 2) return cb(null, this.writeSync(fd, buf.subarray(offset, offset + length)));
      const f = files.get(fd);
      if (!f || !f.writable) return cb(fsError("EBADF"));
      const at = f.flags & O.O_APPEND ? f.size : (position ?? f.pos);
      grow(f, at + length);
      f.data.set(buf.subarray(offset, offset + length), at);
      f.size = Math.max(f.size, at + length);
      if (position == null) f.pos = at + length;
      f.dirty = true;
      cb(null, length);
    },
    fstat(fd, cb) {
      const f = files.get(fd);
      if (!f) return cb(fsError("EBADF"));
      cb(null, statOf(f.dir ? f.stat : { ...f.stat, size: f.size }));
    },
    ftruncate(fd, length, cb) {
      const f = files.get(fd);
      if (!f || !f.writable) return cb(fsError("EBADF"));
      grow(f, length);
      if (length > f.size) f.data.fill(0, f.size, length);
      f.size = length;
      f.dirty = true;
      cb(null);
    },
    fchmod(fd, mode, cb) {
      const f = files.get(fd);
      if (!f) return cb(fsError("EBADF"));
      f.stat = { ...f.stat, mode: (f.stat.mode & ~0o7777) | (mode & 0o7777) };
      simple("chmod", { path: f.path, mode }, cb);
    },
    fchown(fd, uid, gid, cb) { cb(null); },
    chown(path, uid, gid, cb) { cb(null); },
    lchown(path, uid, gid, cb) { cb(null); },
    stat(path, cb) {
      const { result } = op("stat", { path });
      result.error ? cb(fsError(result.error)) : cb(null, statOf(result.stat));
    },
    lstat(path, cb) {
      const { result } = op("lstat", { path });
      result.error ? cb(fsError(result.error)) : cb(null, statOf(result.stat));
    },
    readdir(path, cb) {
      const { result } = op("readdir", { path });
      result.error ? cb(fsError(result.error)) : cb(null, result.names);
    },
    readlink(path, cb) {
      const { result } = op("readlink", { path });
      result.error ? cb(fsError(result.error)) : cb(null, result.target);
    },
    mkdir(path, perm, cb) { simple("mkdir", { path, mode: perm }, cb); },
    rmdir(path, cb) { simple("rmdir", { path }, cb); },
    unlink(path, cb) { simple("unlink", { path }, cb); },
    rename(from, to, cb) { simple("rename", { path: from, to }, cb); },
    symlink(target, path, cb) { simple("symlink", { path, target }, cb); },
    link(existing, path, cb) { simple("link", { path, target: existing }, cb); },
    chmod(path, mode, cb) { simple("chmod", { path, mode }, cb); },
    truncate(path, length, cb) { simple("truncate", { path, size: length }, cb); },
    utimes(path, atime, mtime, cb) { simple("utimes", { path, atime, mtime }, cb); },
  };

  globalThis.blueline = {
    // lock takes the project at root for this tab, returning why not, or "".
    lock(root) {
      return request("api/lock", { root }).result.error ?? "";
    },
    unlock(root) {
      request("api/unlock", { root });
    },

    // start opens a session with the server and runs the editor in it.
    // constants numbers files' flags and modes as the server does, and
    // headers names the request headers.
    async start(wasm, constants, headers) {
      Object.assign(O, constants);
      Object.assign(H, headers);
      const res = await fetch("api/session", { method: "POST", headers: { [H.session]: "new" } });
      if (!res.ok) throw new Error(await res.text());
      const { id, env } = await res.json();
      session = id;
      globalThis.process.cwd = () => env.HOME;
      addEventListener("pagehide", () => navigator.sendBeacon("api/session/close?id=" + encodeURIComponent(id)));
      const go = new Go();
      go.argv = ["blueline"];
      go.env = env;
      const { instance } = await WebAssembly.instantiateStreaming(fetch(wasm), go.importObject);
      await go.run(instance);
    },
  };
})();
