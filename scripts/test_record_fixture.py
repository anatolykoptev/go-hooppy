#!/usr/bin/env python3
"""Offline tests for record_fixture.py: order-independent array union,
type-conflict warnings, is_already_reduced blind spot. Stdlib only; run by
`make py-test`. No network, no token, live mode never exercised."""
# Mutation: restoring "return values[0]" in merge_values makes the order and mixed-kind tests fail.
import contextlib
import importlib.util
import io
import itertools
import json
import os
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
spec = importlib.util.spec_from_file_location("record_fixture", os.path.join(HERE, "record_fixture.py"))
rf = importlib.util.module_from_spec(spec)
spec.loader.exec_module(rf)


def reduce_doc(doc):
    return json.loads(rf.reduce_response(json.dumps(doc).encode()))


def reduce_doc_stderr(doc):
    buf = io.StringIO()
    with contextlib.redirect_stderr(buf):
        out = reduce_doc(doc)
    return out, buf.getvalue()


class OrderIndependenceTests(unittest.TestCase):
    def test_issue_examples_both_orders(self):
        first = reduce_doc({"l": [{"a": 1, "b": 2}, None]})
        second = reduce_doc({"l": [None, {"a": 1, "b": 2}]})
        self.assertEqual(first, {"l": [{"a": 0, "b": 0}]})
        self.assertEqual(second, first)

    def test_mixed_dict_and_scalar_keeps_dict(self):
        out, _ = reduce_doc_stderr({"l": [{"a": 1}, "zz"]})
        self.assertEqual(out, {"l": [{"a": 0}]})

    def test_every_permutation_same_json(self):
        base = [{"a": 1}, {"b": 2}, None, "zz"]
        outputs = set()
        for perm in itertools.permutations(base):
            with contextlib.redirect_stderr(io.StringIO()):
                outputs.add(json.dumps(reduce_doc({"l": list(perm)}), sort_keys=True))
        self.assertEqual(len(outputs), 1)


class TypeConflictWarningTests(unittest.TestCase):
    def test_scalar_type_conflict_warns_at_path(self):
        rf._warned_paths.clear()
        out, err = reduce_doc_stderr({"l": [{"a": "x"}, {"a": 7}]})
        self.assertIn("type conflict at .l.a", err)
        self.assertEqual(out, {"l": [{"a": "str"}]})

    def test_null_next_to_container_is_not_a_conflict(self):
        rf._warned_paths.clear()
        out, err = reduce_doc_stderr({"l": [{"a": None}, {"a": {"deep": 1}}]})
        self.assertEqual(out, {"l": [{"a": {"deep": 0}}]})
        self.assertNotIn("type conflict", err)


class IsAlreadyReducedTests(unittest.TestCase):
    def test_no_scalar_leaves_is_already_reduced(self):
        self.assertTrue(rf.is_already_reduced({"statistics": []}))

    def test_raw_scalar_is_not_already_reduced(self):
        self.assertFalse(rf.is_already_reduced({"a": "x"}))


class SelfCheckTests(unittest.TestCase):
    def test_committed_fixtures_are_fixed_points(self):
        if not os.path.isdir(os.path.join(os.getcwd(), "testdata", "live")):
            self.skipTest("testdata/live not found from this cwd — run from the repo root")
        buf = io.StringIO()
        with contextlib.redirect_stdout(buf), contextlib.redirect_stderr(io.StringIO()):
            rc = rf.self_check()
        self.assertEqual(rc, 0, buf.getvalue())
        self.assertIn("fixed points", buf.getvalue())


if __name__ == "__main__":
    unittest.main()
