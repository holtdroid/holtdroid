---
title: Microphone
description: Make the device's microphone hear a test signal, a file from your media library or your own microphone, from the session page or the API.
sidebar:
  order: 9
---

A redroid device has no microphone of its own: apps that record hear
silence. The **Microphone** row of the session's Device panel (tab **Media**)
replaces what they hear, for every app and every kind of recording (voice
notes, speech recognition, calls in a WebView), until you turn it off.

| Source          | What apps hear                                                             |
| --------------- | -------------------------------------------------------------------------- |
| Off             | Silence, the device's own microphone                                       |
| Line-up tone    | A steady 1 kHz tone at −18 dBFS, the broadcast test tone                   |
| Beeps           | A 100 ms 1 kHz beep at the start of every second, to measure delay         |
| Pink noise      | Steady noise across all frequencies                                        |
| A media file    | An audio file, or the sound of a video, from your media library, on repeat |
| Your microphone | This browser's microphone, live, for as long as you keep it on             |

**Turn off** on the row stops whatever is playing. Choosing another source
stops the one before, including your microphone in another tab.

The row is only there on devices whose microphone can be replaced: redroid
sessions on Android 11 and later. Phones keep their own microphone (and
Holtdroid denies it to the app under test, see
[Phones](/configuration/phones/#sound-microphone-and-camera)).

## Test voice input with a recording

1. Record the phrase you want the app to hear, for example "turn on the
   lights", as an MP3, WAV or Opus file.
2. In the session, open **Media → Microphone** in the Device panel.
3. Under **Media library**, click **Add audio or video** and pick the file.
4. Click the file. The row's summary shows its name, and the file plays on
   repeat.
5. Start voice input in the app. It hears the file as if someone spoke into
   the phone.
6. Click **Turn off** when you're done.

Because the file repeats, it doesn't matter when the app starts listening.
The same file gives the same input on every run, which makes speech
recognition bugs easy to reproduce.

## Talk to the app yourself

1. Open **Media → Microphone** and click **Your microphone** under **Live**.
2. Allow the microphone when the browser asks. It only asks the first time.
3. Speak. Apps hear you until you click **Your microphone** again, pick
   another source, or close the session page.

## Check levels and delay

- **Line-up tone** is a fixed reference level. Use it to check that a level
  meter or waveform in the app reads around −18 dBFS.
- **Beeps** start on every full second. Compare where they land in the app's
  recording to measure how late the audio arrives.
- **Pink noise** is steady sound across all frequencies, useful for noise
  suppression and voice activity detection.

## Media library

The files you add belong to you, not to a session, so every session can play
them. The library also holds the images and videos the
[camera](/concepts/camera/) shows. The microphone row lists only audio and
video files.

Anything ffmpeg reads works: MP3, AAC, Opus, WAV, FLAC, or a video, whose
sound is played. Files keep their format. Nothing is converted on upload,
and the sound is resampled to the rate the app records at.

- **Add audio or video** uploads one or more files. The heading shows how
  much space you use and your quota.
- The trash icon next to a file deletes it. Files stay until you delete
  them.
- Each user has `media.quota` (5 GiB by default; per role and per user in the
  `users` auth mode, see [Authentication](/configuration/authentication/#limits)).
  One file can be up to `media.maxFileSize` (1 GiB).

## From the API

The same choices are in the portal API, as the session's owner or an admin,
with a token that has the `api` scope (see
[access tokens](/configuration/authentication/#access-tokens)):

```sh
# upload an audio file to your media library
curl -H "Authorization: Bearer $HOLTDROID_TOKEN" \
  -F file=@turn-on-the-lights.mp3 https://android.example.com/api/v1/media

# play it into the session's microphone
curl -X PUT -H "Authorization: Bearer $HOLTDROID_TOKEN" -H 'Content-Type: application/json' \
  -d '{"source":"file","mediaId":"<id>"}' \
  https://android.example.com/api/v1/sessions/emulator/abc123/microphone

# a test signal, then silence
curl -X PUT -H "Authorization: Bearer $HOLTDROID_TOKEN" -H 'Content-Type: application/json' \
  -d '{"source":"beeps"}' https://android.example.com/api/v1/sessions/emulator/abc123/microphone
curl -X PUT -H "Authorization: Bearer $HOLTDROID_TOKEN" -H 'Content-Type: application/json' \
  -d '{"source":"off"}' https://android.example.com/api/v1/sessions/emulator/abc123/microphone
```

`source` is `off`, `tone`, `beeps`, `noise` or `file`. Get the ids from
`GET /api/v1/media`. An upload that would go over your quota fails with
`507`. Your own microphone can only be streamed from the session page.

## Limits

- Only redroid sessions on Android 11 and later can replace the microphone.
- If a source stops (a broken file, a microphone that went away), the row
  says **The last source stopped:** and gives the reason.
- People who open the session through a [watch link](/session-tools/live-share/)
  can pick test signals or their own microphone, but not files from the
  owner's library.

## How it works

The agent starts a small helper on the device that registers an Android
audio policy: every recording is routed to a remote submix that the helper
plays into. The agent feeds it with ffmpeg (test signals and files, in real
time) or with the samples your browser sends over a WebSocket (16-bit mono at
48 kHz, about 100 KB/s). When the helper exits, Android drops the policy and
the microphone is silent again.

## Configuration

```yaml title="config.yaml"
media:
  enabled: true # the library and its API; on by default
  quota: 5GiB # per user; 0 = no limit
  maxFileSize: 1GiB # largest file
  storage: # optional: where files go; default is the shared storage under media/
    type: s3
    s3: { endpoint: https://s3.example.com, bucket: holtdroid, prefix: media }
```

Test signals and your microphone work with the library turned off.
