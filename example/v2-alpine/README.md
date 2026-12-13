# v2-alpine example

Demonstrates a `v2` Mopyfile using the `alpine` flavour, `runtime-deps` (installed via `apk`), and `ports`.

```bash
docker build -t v2-alpine:latest -f Mopyfile.yaml .
docker run --rm v2-alpine:latest
```
