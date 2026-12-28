"""Shouts, so a play can tell that the collection is there."""


class FilterModule:
    def filters(self):
        return {"shout": str.upper}
