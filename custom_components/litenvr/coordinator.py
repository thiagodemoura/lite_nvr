"""Data update coordinator for LiteNVR."""

from __future__ import annotations

from datetime import timedelta
import logging

import aiohttp
from homeassistant.core import HomeAssistant
from homeassistant.helpers.update_coordinator import DataUpdateCoordinator, UpdateFailed

from .api import LiteNVRApi
from .const import DEFAULT_SCAN_INTERVAL, DOMAIN

_LOGGER = logging.getLogger(__name__)


class LiteNVRCoordinator(DataUpdateCoordinator[dict]):
    """Poll alarm and camera states from LiteNVR."""

    def __init__(self, hass: HomeAssistant, api: LiteNVRApi) -> None:
        super().__init__(
            hass,
            _LOGGER,
            name=DOMAIN,
            update_interval=timedelta(seconds=DEFAULT_SCAN_INTERVAL),
        )
        self.api = api
        # id do dispositivo "LiteNVR" no registro; as câmeras apontam para ele (via_device_id)
        self.nvr_device_id: str | None = None

    async def _async_update_data(self) -> dict:
        try:
            status = await self.api.async_get_status()
        except (aiohttp.ClientError, TimeoutError, ValueError) as err:
            raise UpdateFailed(f"Unable to fetch LiteNVR status: {err}") from err
        if not isinstance(status, dict) or not isinstance(status.get("cameras"), list):
            raise UpdateFailed("LiteNVR returned an invalid status response")
        return status

    def camera(self, name: str) -> dict | None:
        """Return one camera's status, if it is still configured."""
        if not self.data:
            return None
        return next(
            (
                camera
                for camera in self.data["cameras"]
                if camera.get("name") == name
            ),
            None,
        )
