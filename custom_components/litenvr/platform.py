"""Dynamic camera entity setup helpers."""

from __future__ import annotations

from collections.abc import Callable

from homeassistant.config_entries import ConfigEntry
from homeassistant.helpers.entity_platform import AddEntitiesCallback

from .coordinator import LiteNVRCoordinator

EntityFactory = Callable[[str], list]


def setup_camera_entities(
    entry: ConfigEntry,
    coordinator: LiteNVRCoordinator,
    async_add_entities: AddEntitiesCallback,
    factory: EntityFactory,
) -> None:
    """Add entities for cameras now and when cameras are added later."""
    added: set[str] = set()

    def add_new_cameras() -> None:
        if not coordinator.data:
            return
        new_names = [
            camera["name"]
            for camera in coordinator.data["cameras"]
            if camera.get("name") and camera["name"] not in added
        ]
        if not new_names:
            return
        entities = []
        for name in new_names:
            added.add(name)
            entities.extend(factory(name))
        async_add_entities(entities)

    add_new_cameras()
    entry.async_on_unload(coordinator.async_add_listener(add_new_cameras))
