#!/usr/bin/env python3

import base64
import gc
import json
import os
import stat
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
import wave
from io import BytesIO

MAX_AUDIO_BYTES = 2 * 1024 * 1024
MAX_AUDIO_SECONDS = 30
MAX_RESPONSE_BYTES = 4 * 1024 * 1024
POLL_SECONDS = 5


def read_token():
    token = os.environ.get("EKDBOT_SPEECH_WORKER_TOKEN", "").strip()
    if token:
        return token
    path = os.environ.get("EKDBOT_SPEECH_WORKER_TOKEN_FILE", "").strip()
    if not path:
        raise RuntimeError("EKDBOT_SPEECH_WORKER_TOKEN or its protected file is required")
    info = os.lstat(path)
    if not stat.S_ISREG(info.st_mode) or stat.S_ISLNK(info.st_mode):
        raise RuntimeError("speech worker token file must be a regular, non-symlink file")
    if stat.S_IMODE(info.st_mode) & 0o077:
        raise RuntimeError("speech worker token file must not be accessible by group or other users")
    with open(path, "r", encoding="utf-8") as token_file:
        token = token_file.read().strip()
    if not token:
        raise RuntimeError("speech worker token file is empty")
    return token


def api_origin():
    value = os.environ.get("EKDBOT_API_URL", "https://ekdbot.ekddigital.com").strip().rstrip("/")
    parsed = urllib.parse.urlparse(value)
    loopback = parsed.hostname in ("localhost", "127.0.0.1", "::1")
    if not parsed.netloc or parsed.username or parsed.password or parsed.query or parsed.fragment:
        raise RuntimeError("EKDBOT_API_URL must be an origin")
    if parsed.path not in ("", "/") or (parsed.scheme != "https" and not (parsed.scheme == "http" and loopback)):
        raise RuntimeError("EKDBOT_API_URL must use HTTPS except for loopback development")
    return value


def request_json(origin, token, path, payload=None, expected=(200,)):
    body = None if payload is None else json.dumps(payload).encode("utf-8")
    request = urllib.request.Request(
        origin + path,
        data=body,
        headers={
            "Authorization": "Bearer " + token,
            "Content-Type": "application/json",
        },
        method="POST",
    )
    try:
        with urllib.request.urlopen(request, timeout=20) as response:
            status = response.status
            data = response.read(MAX_RESPONSE_BYTES + 1)
    except urllib.error.HTTPError as error:
        raise RuntimeError("worker API returned HTTP {}".format(error.code)) from None
    if status not in expected:
        raise RuntimeError("worker API returned HTTP {}".format(status))
    if len(data) > MAX_RESPONSE_BYTES:
        raise RuntimeError("worker API response exceeded the size limit")
    if status == 204:
        return None
    try:
        return json.loads(data)
    except (UnicodeDecodeError, json.JSONDecodeError):
        raise RuntimeError("worker API returned invalid JSON") from None


def read_pcm_wav(audio_bytes):
    if len(audio_bytes) > MAX_AUDIO_BYTES:
        raise ValueError("audio exceeded the configured size limit")
    try:
        with wave.open(BytesIO(audio_bytes), "rb") as audio_file:
            if audio_file.getcomptype() != "NONE" or audio_file.getsampwidth() != 2:
                raise ValueError("audio must be uncompressed 16-bit PCM WAV")
            channels = audio_file.getnchannels()
            sample_rate = audio_file.getframerate()
            frame_count = audio_file.getnframes()
            if channels not in (1, 2) or sample_rate < 8000 or sample_rate > 48000:
                raise ValueError("audio must be mono or stereo at 8-48 kHz")
            if frame_count == 0 or frame_count > sample_rate * MAX_AUDIO_SECONDS:
                raise ValueError("audio must be no longer than 30 seconds")
            pcm = audio_file.readframes(frame_count)
    except (wave.Error, EOFError) as error:
        raise ValueError("audio must be a valid PCM WAV file") from error
    expected_bytes = frame_count * channels * 2
    if len(pcm) != expected_bytes:
        raise ValueError("audio WAV data is incomplete")
    return pcm, channels, sample_rate


def transcribe(audio_bytes, model_path):
    pcm, channels, sample_rate = read_pcm_wav(audio_bytes)
    import numpy as np
    import torch
    import torch.nn.functional as functional
    from transformers import WhisperForConditionalGeneration, WhisperProcessor

    samples = np.frombuffer(pcm, dtype="<i2")

    samples = samples.astype(np.float32) / 32768.0
    if channels == 2:
        samples = samples.reshape(-1, 2).mean(axis=1)
    if sample_rate != 16000:
        source = torch.from_numpy(samples).reshape(1, 1, -1)
        length = round(len(samples) * 16000 / sample_rate)
        samples = functional.interpolate(
            source, size=length, mode="linear", align_corners=False
        ).reshape(-1).numpy()

    processor = WhisperProcessor.from_pretrained(model_path, local_files_only=True)
    model = None
    inputs = None
    tokens = None
    attention_mask = None
    try:
        model = WhisperForConditionalGeneration.from_pretrained(
            model_path, local_files_only=True
        ).to("cuda").eval()
        inputs = processor(
            samples,
            sampling_rate=16000,
            return_tensors="pt",
            return_attention_mask=True,
        )
        attention_mask = getattr(inputs, "attention_mask", None)
        with torch.inference_mode():
            tokens = model.generate(
                inputs.input_features.to("cuda"),
                attention_mask=attention_mask.to("cuda") if attention_mask is not None else None,
                max_new_tokens=128,
            )
        transcript = processor.batch_decode(tokens, skip_special_tokens=True)[0].strip()
    finally:
        model = None
        inputs = None
        tokens = None
        attention_mask = None
        del processor
        gc.collect()
        torch.cuda.empty_cache()
    if not transcript:
        raise ValueError("Whisper returned an empty transcript")
    return transcript


def run():
    token = read_token()
    if len(token) < 32:
        raise RuntimeError("speech worker token must contain at least 32 bytes")
    origin = api_origin()
    worker_id = os.environ.get("EKDBOT_WORKER_ID", "spark-whisper").strip()
    if not worker_id or len(worker_id) > 64 or any(
        char not in "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._:-"
        for char in worker_id
    ):
        raise RuntimeError("EKDBOT_WORKER_ID must contain 1-64 supported characters")
    model_path = os.environ.get("EKDBOT_WHISPER_MODEL_PATH", "/home/ci2p/models/Whisper-Base")

    import torch

    if not torch.cuda.is_available():
        raise RuntimeError("Spark CUDA is unavailable; voice jobs will not use a CPU fallback")
    print("Spark speech worker started on {}".format(torch.cuda.get_device_name(0)), flush=True)

    while True:
        job_id = None
        try:
            response = request_json(
                origin,
                token,
                "/v1/worker/speech/jobs/claim",
                {"worker_id": worker_id},
                expected=(200, 204),
            )
            if response is None:
                time.sleep(POLL_SECONDS)
                continue
            job = response.get("job")
            if not isinstance(job, dict) or job.get("kind") != "speech" or not job.get("id"):
                raise RuntimeError("worker API returned an invalid speech job")
            job_id = job["id"]
            audio = base64.b64decode(job.get("audio", ""), validate=True)
            transcript = transcribe(audio, model_path)
            request_json(
                origin,
                token,
                "/v1/worker/speech/jobs/{}/complete".format(job["id"]),
                {"worker_id": worker_id, "output": transcript},
                expected=(204,),
            )
            print("Transcribed speech job {}".format(job["id"]), flush=True)
        except KeyboardInterrupt:
            return
        except Exception as error:
            print("Speech worker operation failed: {}".format(error), file=sys.stderr, flush=True)
            if job_id:
                try:
                    request_json(
                        origin,
                        token,
                        "/v1/worker/speech/jobs/{}/fail".format(job_id),
                        {"worker_id": worker_id, "code": "transcription_failed"},
                        expected=(204,),
                    )
                except Exception as failure_error:
                    print("Could not release speech job {}: {}".format(job_id, failure_error), file=sys.stderr, flush=True)
            time.sleep(POLL_SECONDS)


if __name__ == "__main__":
    run()
