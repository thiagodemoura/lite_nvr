"""Config flow for LiteNVR."""

from __future__ import annotations

import aiohttp
import voluptuous as vol
from homeassistant import config_entries
from homeassistant.const import CONF_PASSWORD, CONF_USERNAME
from homeassistant.core import HomeAssistant
from homeassistant.helpers.aiohttp_client import async_get_clientsession

from .api import validate_base_url
from .const import CONF_BASE_URL, DOMAIN


class InvalidServerResponse(Exception):
    """The configured URL did not return LiteNVR server information."""


async def validate_input(
    hass: HomeAssistant, data: dict[str, str]
) -> dict[str, str]:
    """Validate the connection and return the server title."""
    base_url = validate_base_url(data[CONF_BASE_URL])
    auth = (
        aiohttp.BasicAuth(data[CONF_USERNAME], data[CONF_PASSWORD])
        if data[CONF_USERNAME] or data[CONF_PASSWORD]
        else None
    )
    session = async_get_clientsession(hass)
    async with session.get(
        f"{base_url}/api/info",
        auth=auth,
        timeout=aiohttp.ClientTimeout(total=10),
    ) as response:
        response.raise_for_status()
        info = await response.json()
    if not isinstance(info, dict):
        raise InvalidServerResponse
    return {"title": f"LiteNVR ({info.get('version', 'server')})", "base_url": base_url}


class LiteNVRConfigFlow(config_entries.ConfigFlow, domain=DOMAIN):
    """Configure a LiteNVR server."""

    VERSION = 1

    async def async_step_user(self, user_input: dict | None = None):
        """Handle the initial setup form."""
        errors: dict[str, str] = {}
        if user_input is not None:
            try:
                result = await validate_input(self.hass, user_input)
            except ValueError:
                errors["base"] = "invalid_url"
            except InvalidServerResponse:
                errors["base"] = "invalid_response"
            except aiohttp.ClientResponseError as err:
                errors["base"] = "invalid_auth" if err.status == 401 else "cannot_connect"
            except (aiohttp.ClientError, TimeoutError):
                errors["base"] = "cannot_connect"
            else:
                await self.async_set_unique_id(result["base_url"].casefold())
                self._abort_if_unique_id_configured()
                return self.async_create_entry(
                    title=result["title"],
                    data={
                        CONF_BASE_URL: result["base_url"],
                        CONF_USERNAME: user_input.get(CONF_USERNAME, ""),
                        CONF_PASSWORD: user_input.get(CONF_PASSWORD, ""),
                    },
                )

        schema = vol.Schema(
            {
                vol.Required(CONF_BASE_URL, default="http://litenvr:8080"): str,
                vol.Optional(CONF_USERNAME, default="admin"): str,
                vol.Optional(CONF_PASSWORD, default=""): str,
            }
        )
        return self.async_show_form(
            step_id="user", data_schema=schema, errors=errors
        )
