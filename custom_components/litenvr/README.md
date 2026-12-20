# LiteNVR Home Assistant integration

The LiteNVR integration connects to a LiteNVR server directly over its HTTP API. It does not emulate or require the Agent DVR protocol.

## Install manually

This is a Home Assistant custom integration, not a Helm release or a component installed inside the LiteNVR container. Copy the integration files to Home Assistant's configuration directory:

1. Get the `custom_components/litenvr` folder from this repository. Copy the whole folder, including `manifest.json`, `config_flow.py`, and the `translations` directory.
2. Put it in `<Home Assistant config>/custom_components/litenvr`. The resulting path must be `<Home Assistant config>/custom_components/litenvr/manifest.json`.
   - **Home Assistant OS:** open the `config` share in File Explorer (`\\homeassistant\config`, or `\\<HA-IP>\config`) using the Samba share add-on or another file editor. Create `custom_components` if needed and copy the `litenvr` folder into it.
   - **Home Assistant Container:** copy it into the host directory mounted as `/config`, under `custom_components/litenvr`. For example, if the bind mount is `C:\ha\config:/config`, use `C:\ha\config\custom_components\litenvr`.
3. Restart Home Assistant.
4. In Home Assistant, go to **Settings → Devices & services → Add integration**, search for **LiteNVR**, choose **Access token** (recommended) or **Username and password**, and enter the server URL and credentials.
5. Use the LiteNVR base address, not an address that points to the Home Assistant ingress. For this Kubernetes setup, use `http://nvr-litenvr.cameras.svc.cluster.local:8080` from Home Assistant; from outside the cluster, use `http://nvr.aries.lan.net`. Do not add `/api`.

The Home Assistant host must be able to reach LiteNVR.

### Access token (recommended)

Create the token in the LiteNVR web interface under **Backup and system → Access tokens** (give it a name such as `home-assistant`, optionally an expiry). Copy it right away: it is shown only once. Paste it in the **Access token** step. The token has the same access as the administrator, can be revoked at any time (Home Assistant then reports an authentication failure), and keeps the administrator password out of Home Assistant. Entries created earlier with a username and password keep working unchanged.

### Username and password

When authentication is enabled in LiteNVR you can still enter the administrator's web-interface username and password. Leave both blank when LiteNVR authentication is disabled.

## Deploy when Home Assistant runs on Kubernetes

The integration is Python code loaded by Home Assistant. It is not a separate pod and does not go in the LiteNVR Helm release. Install it under the Home Assistant container's `/config/custom_components/litenvr` directory. Make sure `/config` is backed by persistent storage before copying files; otherwise a pod recreation can remove the integration.

For the Helm chart at `C:\repo\home-assistant`, copy the integration's `.py` and `.json` files (including `translations/pt-BR.json`) into `C:\repo\home-assistant\files\custom_components\litenvr`, preserving the `translations` subfolder. The chart packages them in a ConfigMap and mounts that directory read-only into Home Assistant. Then upgrade the existing release:

```powershell
helm --kubeconfig C:\Users\thiag\.kube\config-aries upgrade --install home-assistant C:\repo\home-assistant --namespace home-assistant --reuse-values --atomic --wait --timeout 5m
```

The chart's pod checksum restarts Home Assistant when the integration files change. Verify the rollout with `kubectl --kubeconfig C:\Users\thiag\.kube\config-aries rollout status deployment/home-assistant -n home-assistant`.

From the repository root in PowerShell, first select the cluster context and find the Home Assistant namespace and pod:

```powershell
kubectl config current-context
kubectl get pods -A | findstr /I "home-assistant hass"
```

Check `kubectl describe pod -n <namespace> <pod>` and confirm `/config` is mounted from the persistent Home Assistant configuration volume. Then copy the integration folder into the pod:

```powershell
$namespace = "<namespace>"
$pod = "<home-assistant-pod>"
kubectl exec -n $namespace $pod -- mkdir -p /config/custom_components
kubectl cp .\custom_components\litenvr "${namespace}/${pod}:/config/custom_components/"
kubectl exec -n $namespace $pod -- test -f /config/custom_components/litenvr/manifest.json
```

If you are not using the Helm chart above, and the pod has more than one container, add `-c <home-assistant-container>` to each `kubectl exec` and `kubectl cp` command. Restart the Home Assistant workload so it loads the new integration. Find whether it is managed by a Deployment or StatefulSet, then restart the matching workload:

```powershell
kubectl get deployments,statefulsets -n $namespace
kubectl rollout restart deployment/<home-assistant-deployment> -n $namespace
kubectl rollout status deployment/<home-assistant-deployment> -n $namespace
```

Use `statefulset/<name>` instead if Home Assistant runs under a StatefulSet. A direct pod copy is a convenient initial install, not a declarative upgrade process.

After Home Assistant is ready, add **LiteNVR** from **Settings → Devices & services → Add integration**. Use an address reachable from the Home Assistant pod. For the LiteNVR Helm release named `nvr` in namespace `cameras`, the in-cluster Service is `nvr-litenvr`, so the address is `http://nvr-litenvr.cameras.svc.cluster.local:8080`. `hassit.aries.lan.net` is the Home Assistant UI address, not the LiteNVR API address. Choose the access-token step and paste a token created in LiteNVR (or enter the administrator username and password).

The integration creates a LiteNVR alarm panel and, for each camera, a camera entity with snapshots and a proxied live MJPEG stream, control switches, motion/recording/online sensors, and a snapshot button. Camera status is refreshed every 10 seconds.

LiteNVR can also publish MQTT discovery entities. If both MQTT discovery and this integration are enabled, Home Assistant may show duplicate devices and entities. Choose one connection method for those entities.
