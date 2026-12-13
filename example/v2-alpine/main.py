import shutil

curl_path = shutil.which("curl")
print(f"Hello from v2-alpine! (curl={curl_path})")
