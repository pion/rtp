# send-h264

Run these commands in `examples/send-h264` to encode one Annex B frame and
send it over UDP to a local RTP receiver.

```sh
ffmpeg -f lavfi -i testsrc=size=1280x720 -frames:v 1 -c:v libx264 -pix_fmt yuv420p output.h264
go run .
```

The receiver prints a shared timestamp and consecutive sequence numbers.
Only the last packet has the marker bit set.
