#!/usr/bin/env python3
import json
import time
from urllib.error import URLError
from urllib.request import Request, urlopen


MODEL = "qwen3-coder:30b"
URL = "http://127.0.0.1:11434/api/generate"
TIMEOUT_SECONDS = 180


def main() -> None:
    payload = {
        "model": MODEL,
        "prompt": "Reply with exactly READY.",
        "stream": False,
        "keep_alive": -1,
        "options": {"num_predict": 1, "temperature": 0},
    }
    request_data = json.dumps(payload).encode()
    deadline = time.monotonic() + TIMEOUT_SECONDS
    last_error: Exception | None = None

    while time.monotonic() < deadline:
        try:
            request = Request(
                URL,
                data=request_data,
                headers={"Content-Type": "application/json"},
            )
            with urlopen(request, timeout=15) as response:
                result = json.load(response)
            if result.get("error"):
                raise RuntimeError(f"Ollama prewarm failed: {result['error']}")
            if result.get("done") is not True:
                raise RuntimeError(f"Ollama did not complete the {MODEL} prewarm")
            print(
                f"Prewarmed {result.get('model', MODEL)}; "
                f"load_duration_ms={result.get('load_duration', 0) // 1_000_000}"
            )
            return
        except (URLError, TimeoutError, json.JSONDecodeError) as error:
            last_error = error
            time.sleep(2)

    raise RuntimeError(
        f"Could not prewarm {MODEL} within {TIMEOUT_SECONDS}s: {last_error}"
    )


if __name__ == "__main__":
    main()
