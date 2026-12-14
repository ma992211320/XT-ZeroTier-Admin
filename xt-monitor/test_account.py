from pathlib import Path
import tempfile
import unittest

from account import Account


class FakeCore:
    def __init__(self):
        self.token = None
        self.calls = []
        self.revoked = set()
        self.serial = 0

    def use_token(self, token):
        self.token = token

    def cloud(self, path, body=None, *, bearer=None):
        self.calls.append((path, body, bearer))
        if path in ("/api/box/handoff", "/api/desktop/login"):
            self.serial += 1
            return {"token": f"{self.serial:064x}", "user": {"username": "test"}}
        if path == "/api/desktop/logout":
            self.revoked.add(bearer)
            return {}
        if self.token in self.revoked:
            self.token = None
            raise ValueError("expired")
        return [{"id": 7}]


class AccountTests(unittest.TestCase):
    def test_box_handoff_remember_switch_and_logout(self):
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            box = folder / "box.bin"
            core = FakeCore()

            def cipher(value, decrypt=False):
                if decrypt:
                    if not value.startswith(b"sealed"):
                        raise ValueError("invalid")
                    return value[6:][::-1]
                return b"sealed" + value[::-1]

            box.write_bytes(cipher(b"1" * 64))
            account = Account(core, folder, cipher=cipher, box_file=box)
            self.assertEqual(account.routers(), [{"id": 7}])
            self.assertEqual(core.calls[0], ("/api/box/handoff", core.calls[0][1], "1" * 64))
            self.assertEqual(core.calls[0][1]["app"], "monitor")
            app_token = core.token
            self.assertNotEqual(app_token, "1" * 64)
            self.assertNotIn(app_token.encode(), account.path.read_bytes())
            account = Account(core, folder, cipher=cipher, box_file=box)
            self.assertEqual(account.routers(), [{"id": 7}])
            self.assertEqual(core.token, app_token)
            self.assertEqual(core.serial, 1)
            core.revoked.add(app_token)
            self.assertEqual(account.routers(), [{"id": 7}])
            self.assertEqual(core.serial, 2)
            box.write_bytes(cipher(b"2" * 64))
            self.assertEqual(account.routers(), [{"id": 7}])
            self.assertEqual(core.serial, 3)
            account.logout()
            self.assertEqual(account.routers(), [])
            self.assertFalse(account.path.exists())
            account.login("x@example.test", "pwd")
            self.assertEqual(account.routers(), [{"id": 7}])
            self.assertEqual(core.serial, 4)
            self.assertEqual(account.routers([]), [{"id": 7}])
            self.assertEqual(core.calls[-1][0], "/api/monitor/routers?connected_networks=")
            self.assertEqual(account.routers(["aaaaaaaaaaaaaaaa"]), [{"id": 7}])
            self.assertEqual(core.calls[-1][0], "/api/monitor/routers?connected_networks=aaaaaaaaaaaaaaaa")


if __name__ == "__main__":
    unittest.main()
