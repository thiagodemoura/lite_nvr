"""LiteNVR camera snapshot button."""

from __future__ import annotations

from homeassistant.components.button import ButtonEntity
from homeassistant.config_entries import ConfigEntry
from homeassistant.core import HomeAssistant
from homeassistant.helpers.entity_platform import AddEntitiesCallback

from .const import DOMAIN
from .coordinator import LiteNVRCoordinator
from .entity import LiteNVREntity
from .platform import setup_camera_entities


async def async_setup_entry(
    hass: HomeAssistant,
    entry: ConfigEntry,
    async_add_entities: AddEntitiesCallback,
) -> None:
    """Set up camera snapshot buttons."""
    coordinator: LiteNVRCoordinator = hass.data[DOMAIN][entry.entry_id]
    setup_camera_entities(
        entry,
        coordinator,
        async_add_entities,
        lambda name: [LiteNVRSnapshotButton(coordinator, entry.entry_id, name)],
    )


class LiteNVRSnapshotButton(LiteNVREntity, ButtonEntity):
    """Request a saved snapshot from LiteNVR."""

    def __init__(
        self, coordinator: LiteNVRCoordinator, entry_id: str, camera_name: str
    ) -> None:
        super().__init__(coordinator, entry_id, camera_name, "snapshot")
        self._attr_icon = "mdi:camera"

    async def async_press(self) -> None:
        """Take and save a camera snapshot."""
        await self.coordinator.api.async_take_snapshot(self._camera_name)
        await self.coordinator.async_request_refresh()
