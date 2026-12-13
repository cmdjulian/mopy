# v2-uv example

Demonstrates a `v2` Mopyfile using the `debian` flavour, `package-manager: uv`, and `./requirements.txt`.

```bash
docker build -t v2-uv:latest -f Mopyfile.yaml .
docker run --rm v2-uv:latest
```
