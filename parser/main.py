import asyncio
import telethon
import os

from parser import Parser
from classificatoranddateextractor import ClassificatorAndDateExtractor



client = telethon.TelegramClient('bulochkasyablokom', api_id, api_hash)

pars = Parser(client, ClassificatorAndDateExtractor())

async def main():
    await client.start()
    await pars.grabChannelIdAndTitle("@fasad")

asyncio.run(main())