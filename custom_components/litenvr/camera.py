"""LiteNVR camera entities."""

from __future__ import annotations

from aiohttp import web
from homeassistant.components.camera import Camera, CameraEntityFeature
from homeassistant.config_entries import ConfigEntry
from homeassistant.core import HomeAssistant
from homeassistant.helpers.entity_platform import AddEntitiesCallback
from homeassistant.helpers.device_registry import DeviceInfo
from homeassistant.helpers.update_coordinator import CoordinatorEntity

from .const import DOMAIN
from .coordinator import LiteNVRCoordinator
from .platform import setup_camera_entities


async def async_setup_entry(
    hass: HomeAssistant,
    entry: ConfigEntry,
    async_add_entities: AddEntitiesCallback,
) -> None:
    """Set up LiteNVR camera entities."""
    coordinator: LiteNVRCoordinator = hass.data[DOMAIN][entry.entry_id]
    setup_camera_entities(
        entry,
        coordinator,
        async_add_entities,
        lambda name: [LiteNVRCamera(coordinator, entry.entry_id, name)],
    )


class LiteNVRCamera(Camera, CoordinatorEntity[LiteNVRCoordinator]):
    """A LiteNVR camera with snapshots and a proxied live MJPEG stream."""

    def __init__(
        self, coordinator: LiteNVRCoordinator, entry_id: str, camera_name: str
    ) -> None:
        Camera.__init__(self)
        CoordinatorEntity.__init__(self, coordinator)
        self._camera_name = camera_name
        self._attr_has_entity_name = True
        self._attr_translation_key = "camera"
        self._attr_unique_id = f"{entry_id}_{camera_name}_camera"
        self._attr_model = "IP camera"
        self._attr_supported_features = CameraEntityFeature.ON_OFF
        camera = coordinator.camera(camera_name) or {}
        self._attr_device_info = DeviceInfo(
            identifiers={(DOMAIN, f"{entry_id}_{camera_name}")},
            name=camera.get("title", camera_name),
            manufacturer="LiteNVR",
            model="IP camera",
            via_device_id=coordinator.nvr_device_id,
        )

    @property
    def is_on(self) -> bool:
        """Return whether the camera is enabled in LiteNVR."""
        camera = self.coordinator.camera(self._camera_name)
        return bool(camera and camera.get("enabled"))

    @property
    def is_recording(self) -> bool:
        """Return whether LiteNVR is recording this camera."""
        camera = self.coordinator.camera(self._camera_name)
        return bool(camera and camera.get("recording"))

    @property
    def available(self) -> bool:
        """Return whether the server and camera status are available."""
        return super().available and self.coordinator.camera(self._camera_name) is not None

    async def async_camera_image(
        self, width: int | None = None, height: int | None = None
    ) -> bytes | None:
        """Return the latest LiteNVR snapshot."""
        if not self.is_on:
            return None
        return await self.coordinator.api.async_get_camera_image(self._camera_name)

    async def handle_async_mjpeg_stream(
        self, request: web.Request
    ) -> web.StreamResponse:
        """Proxy the authenticated LiteNVR MJPEG stream."""
        if not self.is_on:
            raise web.HTTPServiceUnavailable
        return await self.coordinator.api.async_stream_camera(
            self._camera_name, request
        )

    async def async_turn_on(self, **kwargs) -> None:
        """Enable the camera."""
        await self.coordinator.api.async_set_camera_flag(
            self._camera_name, "enabled", True
        )
        await self.coordinator.async_request_refresh()

    async def async_turn_off(self, **kwargs) -> None:
        """Disable the camera."""
        await self.coordinator.api.async_set_camera_flag(
            self._camera_name, "enabled", False
        )
        await self.coordinator.async_request_refresh()
