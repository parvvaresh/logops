#!/usr/bin/env python3
"""Generate controlled traffic for the local LogOps logging lab."""
import argparse
import os
import random
import time
import uuid
from smoke_test import api

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--count", type=int, default=30)
    parser.add_argument("--interval", type=float, default=0.25)
    args = parser.parse_args()
    if not 1 <= args.count <= 1000 or not 0 <= args.interval <= 60:
        parser.error("count must be 1..1000 and interval must be 0..60")

    login = api("POST", "/api/v1/auth/login", 200, {
        "username": os.getenv("DEMO_USERNAME", "demo"),
        "password": os.getenv("DEMO_PASSWORD", "logops-demo-only"),
    })
    for i in range(args.count):
        mode = random.choices(["success", "decline", "timeout"], weights=[7, 2, 1])[0]
        trace = "traffic-" + uuid.uuid4().hex[:16]
        result = api("POST", "/api/v1/orders", 201, {
            "product": random.choice(["book", "mouse", "headphones"]),
            "quantity": random.randint(1, 5),
            "payment_mode": mode,
        }, login["access_token"], trace)
        print(f"{i+1}/{args.count} | {mode:7s} | {result['status']:15s} | {trace}", flush=True)
        time.sleep(args.interval)

if __name__ == "__main__":
    main()
