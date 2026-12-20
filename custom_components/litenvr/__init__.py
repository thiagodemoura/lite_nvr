"""LiteNVR Home Assistant integration."""

from __future__ import annotations

from homeassistant.config_entries import ConfigEntry
from homeassistant.const import Platform
from homeassistant.core import HomeAssistant
from homeassistant.helpers import device_registry as dr

from .api import LiteNVRApi
from .const import CONF_BASE_URL, CONF_TOKEN, DOMAIN
from .coordinator import LiteNVRCoordinator

PLATFORMS = [
    Platform.ALARM_CONTROL_PANEL,
    Platform.BINARY_SENSOR,
    Platform.BUTTON,
    Platform.CAMERA,
    Platform.SWITCH,
]


async def async_setup_entry(hass: HomeAssistant, entry: ConfigEntry) -> bool:
    """Set up LiteNVR from a config entry."""
    api = LiteNVRApi(
        hass,
        entry.data[CONF_BASE_URL],
        entry.data.get("username", ""),
        entry.data.get("password", ""),
        entry.data.get(CONF_TOKEN, ""),
    )
    coordinator = LiteNVRCoordinator(hass, api)
    await coordinator.async_config_entry_first_refresh()
    # O dispositivo do servidor precisa existir antes das câmeras: elas apontam para o id dele.
    nvr = dr.async_get(hass).async_get_or_create(
        config_entry_id=entry.entry_id,
        identifiers={(DOMAIN, entry.entry_id)},
        name="LiteNVR",
        manufacturer="LiteNVR",
        model="Network video recorder",
    )
    coordinator.nvr_device_id = nvr.id
    hass.data.setdefault(DOMAIN, {})[entry.entry_id] = coordinator
    await hass.config_entries.async_forward_entry_setups(entry, PLATFORMS)
    return True


async def async_unload_entry(hass: HomeAssistant, entry: ConfigEntry) -> bool:
    """Unload LiteNVR platforms."""
    if not await hass.config_entries.async_unload_platforms(entry, PLATFORMS):
        return False
    hass.data[DOMAIN].pop(entry.entry_id)
    return True
