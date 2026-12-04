import ast
import pathlib
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[1]
SOURCE = (ROOT / "main.py").read_text(encoding="utf-8")


class DeploymentContractTests(unittest.TestCase):
    def test_python_source_parses(self):
        ast.parse(SOURCE)

    def test_flask_entrypoint_is_exposed(self):
        tree = ast.parse(SOURCE)
        aliases = {
            node.targets[0].id
            for node in tree.body
            if isinstance(node, ast.Assign)
            and len(node.targets) == 1
            and isinstance(node.targets[0], ast.Name)
            and isinstance(node.value, ast.Name)
        }
        self.assertIn("app", aliases)

    def test_serverless_routes_exist(self):
        tree = ast.parse(SOURCE)
        paths = set()
        for node in tree.body:
            if not isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef)):
                continue
            for decorator in node.decorator_list:
                if isinstance(decorator, ast.Call) and isinstance(decorator.func, ast.Attribute):
                    if decorator.func.attr in {"get", "post", "route"} and decorator.args:
                        arg = decorator.args[0]
                        if isinstance(arg, ast.Constant) and isinstance(arg.value, str):
                            paths.add(arg.value)
        self.assertIn("/telegram/webhook", paths)
        self.assertIn("/api/set-webhook", paths)
        self.assertIn("/api/cleanup-links", paths)
        self.assertIn("/miniapp", paths)
        self.assertIn("WEB_APP_ENTRY_URL", SOURCE)
        self.assertIn("continuing Mini App initialization", SOURCE)

    def test_invite_cleanup_uses_supported_api_and_durable_collection(self):
        self.assertIn('db["web_invite_cleanup"]', SOURCE)
        self.assertIn('telegram_api_call("revokeChatInviteLink"', SOURCE)
        self.assertNotIn("deleteChatInviteLink", SOURCE)
        self.assertNotIn("threading.Timer(max(0, expires_at", SOURCE)

    def test_owner_interaction_state_is_mongo_backed(self):
        self.assertIn('MongoStateMap(bot_state_collection, "pending")', SOURCE)
        self.assertIn('MongoStateMap(bot_state_collection, "pending_broadcast")', SOURCE)
        self.assertIn("pending.refresh()", SOURCE)
        self.assertIn("pending_broadcast.refresh()", SOURCE)
        self.assertIn("owner_ui_state.refresh()", SOURCE)


if __name__ == "__main__":
    unittest.main()
