"""Async API client for LiteNVR."""

from __future__ import annotations

from urllib.parse import quote, urlsplit, urlunsplit

import aiohttp
from aiohttp import web
from homeassistant.core import HomeAssistant
from homeassistant.helpers.aiohttp_client import async_get_clientsession


class LiteNVRApi:
    """Communicate with a LiteNVR server over its HTTP API."""

    def __init__(
        self,
        hass: HomeAssistant,
        base_url: str,
        username: str,
        password: str,
        token: str = "",
    ) -> None:
        self._session = async_get_clientsession(hass)
        self._base_url = base_url.rstrip("/")
        # A personal access token (Bearer) replaces the username and password.
        self._headers = {"Authorization": f"Bearer {token}"} if token else None
        self._auth = (
            aiohttp.BasicAuth(username, password)
            if not token and (username or password)
            else None
        )

    async def async_get_info(self) -> dict:
        """Return server information."""
        return await self._request_json("GET", "api/info")

    async def async_get_status(self) -> dict:
        """Return alarm and camera status."""
        return await self._request_json("GET", "api/status")

    async def async_set_camera_flag(self, name: str, flag: str, enabled: bool) -> None:
        """Set a camera control."""
        await self._request_json(
            "POST",
            f"api/cameras/{quote(name, safe='')}/{quote(flag, safe='')}",
            json={"on": enabled},
        )

    async def async_set_alarm(self, command: str) -> None:
        """Set the alarm state."""
        await self._request_json("POST", "api/alarm", json={"command": command})

    async def async_take_snapshot(self, name: str) -> dict:
        """Save a camera snapshot."""
        return await self._request_json(
            "POST",
            f"api/cameras/{quote(name, safe='')}/snapshot",
            json={},
        )

    async def async_get_camera_image(self, name: str) -> bytes:
        """Fetch the latest camera image."""
        path = f"api/cameras/{quote(name, safe='')}/snapshot.jpg"
        async with self._session.get(
            self._url(path),
            auth=self._auth,
            headers=self._headers,
            timeout=aiohttp.ClientTimeout(total=15),
        ) as response:
            response.raise_for_status()
            return await response.read()

    async def async_stream_camera(self, name: str, request: web.Request) -> web.StreamResponse:
        """Proxy LiteNVR's authenticated MJPEG feed to Home Assistant."""
        path = f"api/cameras/{quote(name, safe='')}/live.mjpg"
        async with self._session.get(
            self._url(path),
            auth=self._auth,
            headers=self._headers,
            timeout=aiohttp.ClientTimeout(total=None, sock_connect=10),
        ) as upstream:
            upstream.raise_for_status()
            response = web.StreamResponse(
                headers={
                    "Content-Type": upstream.headers.get(
                        "Content-Type", "multipart/x-mixed-replace; boundary=frame"
                    ),
                    "Cache-Control": "no-store",
                }
            )
            await response.prepare(request)
            async for chunk in upstream.content.iter_chunked(64 * 1024):
                await response.write(chunk)
            return response

    async def _request_json(self, method: str, path: str, **kwargs) -> dict:
        async with self._session.request(
            method,
            self._url(path),
            auth=self._auth,
            headers=self._headers,
            timeout=aiohttp.ClientTimeout(total=15),
            **kwargs,
        ) as response:
            response.raise_for_status()
            if response.status == 204:
                return {}
            return await response.json()

    def _url(self, path: str) -> str:
        """Join an API path to the configured URL, preserving any base path."""
        parsed = urlsplit(self._base_url)
        base_path = parsed.path.rstrip("/")
        return urlunsplit(
            (parsed.scheme, parsed.netloc, f"{base_path}/{path}", "", "")
        )


def validate_base_url(base_url: str) -> str:
    """Validate and normalize a configured LiteNVR URL."""
    parsed = urlsplit(base_url.strip())
    if parsed.scheme not in ("http", "https") or not parsed.hostname:
        raise ValueError("invalid_url")
    if parsed.username or parsed.password or parsed.query or parsed.fragment:
        raise ValueError("invalid_url")
    return urlunsplit((parsed.scheme, parsed.netloc, parsed.path.rstrip("/"), "", ""))
