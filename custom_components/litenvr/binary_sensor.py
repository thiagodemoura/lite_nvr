"""LiteNVR camera status sensors."""

from __future__ import annotations

from homeassistant.components.binary_sensor import (
    BinarySensorDeviceClass,
    BinarySensorEntity,
)
from homeassistant.config_entries import ConfigEntry
from homeassistant.core import HomeAssistant
from homeassistant.helpers.entity_platform import AddEntitiesCallback

from .const import DOMAIN
from .coordinator import LiteNVRCoordinator
from .entity import LiteNVREntity
from .platform import setup_camera_entities

SENSORS = {
    "motion": ("Motion", BinarySensorDeviceClass.MOTION),
    "recording": ("Recording", BinarySensorDeviceClass.RUNNING),
    "online": ("Online", BinarySensorDeviceClass.CONNECTIVITY),
}


async def async_setup_entry(
    hass: HomeAssistant,
    entry: ConfigEntry,
    async_add_entities: AddEntitiesCallback,
) -> None:
    """Set up camera status sensors."""
    coordinator: LiteNVRCoordinator = hass.data[DOMAIN][entry.entry_id]

    def create(camera_name: str) -> list[BinarySensorEntity]:
        return [
            LiteNVRStatusSensor(coordinator, entry.entry_id, camera_name, key)
            for key in SENSORS
        ]

    setup_camera_entities(entry, coordinator, async_add_entities, create)


class LiteNVRStatusSensor(LiteNVREntity, BinarySensorEntity):
    """Expose a LiteNVR camera status as a binary sensor."""

    def __init__(
        self,
        coordinator: LiteNVRCoordinator,
        entry_id: str,
        camera_name: str,
        sensor: str,
    ) -> None:
        _, device_class = SENSORS[sensor]
        super().__init__(coordinator, entry_id, camera_name, sensor)
        self._sensor = sensor
        self._attr_device_class = device_class
        if sensor == "online":
            self._attr_entity_registry_enabled_default = False

    @property
    def is_on(self) -> bool | None:
        """Return the current status."""
        camera = self.coordinator.camera(self._camera_name)
        if camera is None:
            return None
        return camera.get(self._sensor)
