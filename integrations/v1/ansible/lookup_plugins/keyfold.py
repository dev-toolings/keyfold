"""A single, owner-bound field. Never interpolate a reference or open a vault."""

import os

from ansible.errors import AnsibleError
from ansible.plugins.lookup import LookupBase


class LookupModule(LookupBase):
    def run(self, terms, variables=None, **kwargs):
        if terms != ["approved.value"] or kwargs:
            raise AnsibleError("Keyfold field not approved")
        if (variables or {}).get("ansible_check_mode", False):
            return [""]
        value = os.environ.get("KEYFOLD_APPROVED_VALUE")
        if not value:
            raise AnsibleError("Keyfold reference unavailable")
        return [value]
