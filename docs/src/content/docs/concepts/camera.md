---
title: Camera
description: Give the device a camera that shows a test card, an image or video from your media library, or your own camera, and switch it from the session page or the API.
sidebar:
  order: 10
---

redroid devices have no camera of their own. Sessions on Android 13, 14 and
15 get one from Holtdroid: a back camera that any app can open (Camera2,
CameraX, a WebView's `getUserMedia`). The **Camera** row of the session's
Device panel (tab **Media**) chooses what it shows.

| Source       | What apps see                                                                          |
| ------------ | -------------------------------------------------------------------------------------- |
| Test card    | SMPTE color bars with the date and a running clock, the default                        |
| No picture   | A black frame, as from a covered lens                                                  |
| A media file | An image (a QR code, a document, a face) or a video from your media library, on repeat |
| Your camera  | This browser's camera, live, for as long as you keep it on                             |

The clock on the test card shows at a glance whether the picture an app got
is live, frozen or late. Images and videos are scaled to fill the frame the
app asked for and cut at the center, so any aspect ratio works. The picture
is upright on a phone held in portrait, as with a real back camera.

## Show a QR code to the app

1. Save the QR code as an image (PNG or JPEG). Leave a quiet margin around
   it.
2. In the session, open **Media → Camera** in the Device panel.
3. Under **Media library**, click **Add an image or a video** and pick the
   file. It shows up in the list with its size.
4. Click the file. It becomes the picture, and the row's summary shows its
   name.
5. Open the scanner in the app. The row says **in use** while the app has
   the camera open, and the header reads **An app is looking: …**.

Documents, ID cards and faces work the same way. Use an image for anything
an app has to recognise. A video plays on repeat, which is good for testing
how an app handles motion.

## Use your own camera

1. Open **Media → Camera** and click **Your camera** under **Live**.
2. Allow the camera when the browser asks. It only asks the first time.
3. Point your camera at whatever the app should see.

Your camera sends 15 frames a second (about 3–7 Mbit/s up). It stops when
you click **Your camera** again, pick another source, or close the session
page.

## Check a frozen or late picture

Keep the **Test card**, open the camera in the app, and compare the clock on
the card with the device's clock. A clock that stops means the app shows a
frozen frame. A clock that lags means the preview is late.

## Media library

Images and videos come from the same library as the
[microphone](/concepts/microphone/)'s files, and you can add them from
either row. The files belong to you, not to a session, so every session you
start can show them. The camera row lists only images and videos.

- **Add an image or a video** uploads one or more files. The heading shows
  how much space you use and your quota.
- The trash icon next to a file deletes it.
- Each user has `media.quota` (5 GiB by default). One file can be up to
  `media.maxFileSize` (1 GiB). See
  [Microphone → Configuration](/concepts/microphone/#configuration).

If the server turned the library off (`media.enabled: false`), the row offers
only the test card, no picture and your camera.

## From the API

The same choices are in the portal API, as the session's owner or an admin.
The token needs the `api` scope (see
[access tokens](/configuration/authentication/#access-tokens)).

```sh
# upload an image to your media library
curl -H "Authorization: Bearer $HOLTDROID_TOKEN" \
  -F file=@qr.png https://android.example.com/api/v1/media

# list your library (ids, names, kinds, quota)
curl -H "Authorization: Bearer $HOLTDROID_TOKEN" https://android.example.com/api/v1/media

# show that image on the session's camera
curl -X PUT -H "Authorization: Bearer $HOLTDROID_TOKEN" -H 'Content-Type: application/json' \
  -d '{"source":"file","mediaId":"<id>"}' \
  https://android.example.com/api/v1/sessions/emulator/abc123/camera

# back to the test card
curl -X PUT -H "Authorization: Bearer $HOLTDROID_TOKEN" -H 'Content-Type: application/json' \
  -d '{"source":"bars"}' https://android.example.com/api/v1/sessions/emulator/abc123/camera
```

`source` is `bars` (test card), `black` (no picture) or `file`. A sound file
is refused, because it has no picture. Your own camera can only be streamed
from the session page.

Programs that talk to the device agent directly, without the portal (for
example through `agentproxy` or `contract.AgentClient.UploadCamera`), can
send the picture in the request body instead of a link the device would
have to download. The agent takes an image or a video of up to 64 MiB and
shows it right away; the portal's session proxy refuses this call.

```sh
curl -X PUT -H 'Content-Type: image/png' --data-binary @qr.png \
  "$AGENT_URL/v1/camera/file?file=qr.png"
```

## Limits

- Only redroid sessions on Android 13, 14 and 15 have the camera. Android 11
  and 12, and phones, don't get it, and the row is hidden.
- There is one back camera. There is no front camera.
- If a source stops (a broken file, a camera that went away), the row says
  **The last source stopped:** and gives the reason.
- People who open the session through a [watch link](/session-tools/live-share/)
  can pick the test card, no picture or their own camera, but not files from
  the owner's library.

## Load

Nothing renders while no app uses the camera: the agent makes frames only
for an open camera. On Android 15 the camera HAL itself starts when an app
opens the camera and exits a few seconds after it closes it. On 13 and 14 it
stays up but idle (about 16 MB of memory, no CPU), because their
cameraserver can't cope with a stopped one. While one is open, a 1080p stream
costs about a third of a CPU core (ffmpeg making the picture and the HAL
copying it into the app's buffers).

## How it works

holtdroid-redroid's images for Android 13 to 15 carry a small camera HAL
(an AIDL camera provider, lazy on 15). When an app configures a stream, it
connects to the agent over the abstract socket `@holtdroid-camera`, asks for
the largest stream's size and reads raw frames that ffmpeg renders from the
chosen source. It scales them into each of the app's buffers and encodes
JPEGs for still captures on the CPU, without the GPU.
