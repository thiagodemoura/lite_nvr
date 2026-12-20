"""Shared entity helpers for LiteNVR."""

from __future__ import annotations

from homeassistant.helpers.device_registry import DeviceInfo
from homeassistant.helpers.update_coordinator import CoordinatorEntity

from .const import DOMAIN
from .coordinator import LiteNVRCoordinator


class LiteNVREntity(CoordinatorEntity[LiteNVRCoordinator]):
    """Base class for LiteNVR entities."""

    _attr_has_entity_name = True

    def __init__(
        self,
        coordinator: LiteNVRCoordinator,
        entry_id: str,
        camera_name: str | None,
        entity_key: str,
    ) -> None:
        super().__init__(coordinator)
        self._camera_name = camera_name
        self._attr_translation_key = entity_key
        self._attr_unique_id = f"{entry_id}_{camera_name or 'server'}_{entity_key}"
        if camera_name is None:
            self._attr_device_info = DeviceInfo(
                identifiers={(DOMAIN, entry_id)},
                name="LiteNVR",
                manufacturer="LiteNVR",
                model="Network video recorder",
            )
        else:
            camera = coordinator.camera(camera_name) or {}
            self._attr_device_info = DeviceInfo(
                identifiers={(DOMAIN, f"{entry_id}_{camera_name}")},
                name=camera.get("title", camera_name),
                manufacturer="LiteNVR",
                model="IP camera",
                via_device_id=coordinator.nvr_device_id,
            )

    @property
    def available(self) -> bool:
        """Return whether the server and this camera are available."""
        if not super().available:
            return False
        return self._camera_name is None or self.coordinator.camera(self._camera_name) is not None
