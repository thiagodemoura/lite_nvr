"""LiteNVR alarm control panel."""

from __future__ import annotations

from homeassistant.components.alarm_control_panel import (
    AlarmControlPanelEntity,
    AlarmControlPanelEntityFeature,
    AlarmControlPanelState,
)
from homeassistant.config_entries import ConfigEntry
from homeassistant.core import HomeAssistant
from homeassistant.helpers.entity_platform import AddEntitiesCallback

from .const import DOMAIN
from .coordinator import LiteNVRCoordinator
from .entity import LiteNVREntity


async def async_setup_entry(
    hass: HomeAssistant,
    entry: ConfigEntry,
    async_add_entities: AddEntitiesCallback,
) -> None:
    """Set up the LiteNVR alarm entity."""
    coordinator: LiteNVRCoordinator = hass.data[DOMAIN][entry.entry_id]
    async_add_entities([LiteNVRAlarm(coordinator, entry.entry_id)])


class LiteNVRAlarm(LiteNVREntity, AlarmControlPanelEntity):
    """Control LiteNVR's alarm."""

    def __init__(self, coordinator: LiteNVRCoordinator, entry_id: str) -> None:
        super().__init__(coordinator, entry_id, None, "alarm")
        self._attr_code_arm_required = False
        self._attr_code_format = None
        self._attr_supported_features = (
            AlarmControlPanelEntityFeature.ARM_AWAY
            | AlarmControlPanelEntityFeature.ARM_HOME
        )

    @property
    def alarm_state(self) -> AlarmControlPanelState | None:
        """Return LiteNVR's alarm state."""
        if not self.coordinator.data:
            return None
        state = self.coordinator.data.get("alarm")
        try:
            return AlarmControlPanelState(state)
        except ValueError:
            return None

    async def async_alarm_disarm(self, code: str | None = None) -> None:
        """Disarm the alarm."""
        await self._set_alarm("DISARM")

    async def async_alarm_arm_away(self, code: str | None = None) -> None:
        """Arm away."""
        await self._set_alarm("ARM_AWAY")

    async def async_alarm_arm_home(self, code: str | None = None) -> None:
        """Arm home."""
        await self._set_alarm("ARM_HOME")

    async def _set_alarm(self, command: str) -> None:
        await self.coordinator.api.async_set_alarm(command)
        await self.coordinator.async_request_refresh()
