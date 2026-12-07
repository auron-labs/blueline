# Website

A static page built from `.blueline/Website.ble`.

```sh
bun install --frozen-lockfile
SENTRY_DSN=<dsn> bun run build
```

Serve `dist/`. `SENTRY_DSN` is compiled into the page; without it nothing is reported.

The images in `img/` are exports of design layers. After changing those layers, export them again:

```sh
blueline-cli export ../.blueline/Website.ble --node shot-editor,frame-272,frame-295,frame-345,frame-354 -f webp --scale 2 -o layers.zip
```

The files in the zip, in `--node` order, replace `editor.webp`, `week-before.webp`, `week-after.webp`, `welcome-light.webp` and `welcome-dark.webp`.
