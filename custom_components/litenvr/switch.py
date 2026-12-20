"""LiteNVR camera control switches."""

from __future__ import annotations

from homeassistant.components.switch import SwitchEntity
from homeassistant.config_entries import ConfigEntry
from homeassistant.core import HomeAssistant
from homeassistant.helpers.entity_platform import AddEntitiesCallback

from .const import DOMAIN
from .coordinator import LiteNVRCoordinator
from .entity import LiteNVREntity
from .platform import setup_camera_entities

CONTROLS = {
    "enabled": ("Camera enabled", "enabled", "mdi:cctv"),
    "record": ("Recording", "record_enabled", "mdi:record-rec"),
    "motion_detection": ("Motion detection", "motion_enabled", "mdi:motion-sensor"),
    "alerts": ("Motion alerts", "alerts_enabled", "mdi:bell-ring"),
}


async def async_setup_entry(
    hass: HomeAssistant,
    entry: ConfigEntry,
    async_add_entities: AddEntitiesCallback,
) -> None:
    """Set up camera control switches."""
    coordinator: LiteNVRCoordinator = hass.data[DOMAIN][entry.entry_id]

    def create(camera_name: str) -> list[SwitchEntity]:
        return [
            LiteNVRControlSwitch(coordinator, entry.entry_id, camera_name, key)
            for key in CONTROLS
        ]

    setup_camera_entities(entry, coordinator, async_add_entities, create)


class LiteNVRControlSwitch(LiteNVREntity, SwitchEntity):
    """A LiteNVR camera control switch."""

    def __init__(
        self,
        coordinator: LiteNVRCoordinator,
        entry_id: str,
        camera_name: str,
        control: str,
    ) -> None:
        _, _, icon = CONTROLS[control]
        super().__init__(coordinator, entry_id, camera_name, control)
        self._control = control
        self._attr_icon = icon

    @property
    def is_on(self) -> bool | None:
        """Return the current control state."""
        camera = self.coordinator.camera(self._camera_name)
        if camera is None:
            return None
        return camera.get(CONTROLS[self._control][1])

    async def async_turn_on(self, **kwargs) -> None:
        """Enable this camera control."""
        await self.coordinator.api.async_set_camera_flag(
            self._camera_name, self._control, True
        )
        await self.coordinator.async_request_refresh()

    async def async_turn_off(self, **kwargs) -> None:
        """Disable this camera control."""
        await self.coordinator.api.async_set_camera_flag(
            self._camera_name, self._control, False
        )
        await self.coordinator.async_request_refresh()
