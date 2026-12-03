import io
import unittest
import wave

from voice_worker import read_pcm_wav


def make_wav(sample_rate, seconds, channels=1, sample_width=2):
    buffer = io.BytesIO()
    frame_count = sample_rate * seconds
    with wave.open(buffer, "wb") as audio_file:
        audio_file.setnchannels(channels)
        audio_file.setsampwidth(sample_width)
        audio_file.setframerate(sample_rate)
        audio_file.writeframes(b"\0" * frame_count * channels * sample_width)
    return buffer.getvalue()


class ReadPCMWavTests(unittest.TestCase):
    def test_accepts_bounded_mono_pcm(self):
        pcm, channels, sample_rate = read_pcm_wav(make_wav(16000, 1))

        self.assertEqual(len(pcm), 32000)
        self.assertEqual(channels, 1)
        self.assertEqual(sample_rate, 16000)

    def test_rejects_audio_longer_than_thirty_seconds(self):
        with self.assertRaisesRegex(ValueError, "30 seconds"):
            read_pcm_wav(make_wav(8000, 31))

    def test_rejects_unsupported_sample_width(self):
        with self.assertRaisesRegex(ValueError, "16-bit PCM"):
            read_pcm_wav(make_wav(16000, 1, sample_width=1))


if __name__ == "__main__":
    unittest.main()
