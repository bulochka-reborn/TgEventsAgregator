import asyncio

import psycopg2
import redis
import telethon
import os

from parser_manager import ParserManager
from parser import Parser
from classificatoranddateextractor import ClassificatorAndDateExtractor

api_id = 32229608
api_hash = "40f5c6d7db6db882dfd967de71bc8d54"
redis_pass = "packshot"
pg_pass = "packshot"

client = telethon.TelegramClient('bulochkasyablokom', api_id, api_hash)

pars = Parser(client, ClassificatorAndDateExtractor())

redis_client = redis.asyncio.Redis(host='localhost', port=6379, db=0, password=redis_pass)

db_connection = psycopg2.connect(host='localhost', port=5432, dbname="tgagregator", user="postgres", password=pg_pass)

async def main():
    manager = ParserManager(0, pars, redis_client, "parserWorkers", "parsersStream", 1000, db_connection)

    await manager.setupStream(

    await manager.mainLoop()

asyncio.run(main())