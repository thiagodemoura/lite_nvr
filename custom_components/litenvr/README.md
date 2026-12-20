# LiteNVR Home Assistant integration

The LiteNVR integration connects to a LiteNVR server directly over its HTTP API. It does not emulate or require the Agent DVR protocol.

## Install manually

1. Copy the `litenvr` folder into your Home Assistant configuration directory at `custom_components/litenvr`.
2. Restart Home Assistant.
3. Go to **Settings → Devices & services → Add integration**, search for **LiteNVR**, and enter the server URL and credentials.
4. Use the LiteNVR base address, for example `http://192.168.88.228:8080`. Do not add `/api`.

The Home Assistant host must be able to reach LiteNVR. When HTTP Basic authentication is enabled in LiteNVR, enter its web-interface username and password. Leave both credentials blank when LiteNVR authentication is disabled.

The integration creates a LiteNVR alarm panel and, for each camera, a camera entity with snapshots and a proxied live MJPEG stream, control switches, motion/recording/online sensors, and a snapshot button. Camera status is refreshed every 10 seconds.

LiteNVR can also publish MQTT discovery entities. If both MQTT discovery and this integration are enabled, Home Assistant may show duplicate devices and entities. Choose one connection method for those entities.
