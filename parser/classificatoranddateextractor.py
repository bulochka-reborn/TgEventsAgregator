import pymorphy3
import re
from typing import Union

import torch
from transformers import AutoTokenizer
from geracl import GeraclHF, ZeroShotClassificationPipeline
import datetime


class ClassificatorAndDateExtractor:
    POTENTIAL_MARKERS_AND_SCORES = (
        (r"\b((0?[1-9]|[12][0-9]|3[01]) (январь|март|май|июль|август|октябрь|декабрь)|(0?[1-9]|[12][0-9]|30) (апрель|июнь|сентябрь|ноябрь)|(0?[1-9]|1[0-9]|2[0-9]) февраль)\b", 2),
        (r"[^a-zA-Z0-9а-яА-Я]*((понедельник|пн)|(вторник|вт)|(среда|ср)|(четверг|чт)|(пятница|пт)|(суббота|сб)|(воскресенье|вс))[^a-zA-Z0-9а-яА-Я]*", 1),
        (r"\b((0[1-9]|[12][0-9]|3[01])\.(01|03|05|07|08|10|12)|(0[1-9]|[12][0-9]|30)\.(04|06|09|11)|(0[1-9]|1[0-9]|2[0-8])\.02)\b", 2),  # хочу убить себя
        (r"\b(([01]?[0-9]|2[0-3])(:|\.)([0-5][0-9]|60))\b", 2),
        (r"\b(число|дата|время)\b", 1),
        (r"\b(место|локация)\b", 1),
        (r"\b(мероприятие|событие)\b", 1)
    )

    DATE_EXTRACT_PATTERNS = [
        r"\b((0?[1-9]|[12][0-9]|3[01]) (январь|март|май|июль|август|октябрь|декабрь)|(0?[1-9]|[12][0-9]|30) (апрель|июнь|сентябрь|ноябрь)|(0?[1-9]|1[0-9]|2[0-9]) февраль)\b",
        r"\b((0[1-9]|[12][0-9]|3[01])\.(01|03|05|07|08|10|12)|(0[1-9]|[12][0-9]|30)\.(04|06|09|11)|(0[1-9]|1[0-9]|2[0-8])\.02)\b"
    ]

    MONTHS_TEXT_TO_INT = {
        'январь': 1, 'февраль': 2, 'март': 3, 'апрель': 4, 'май': 5, 'июнь': 6, # глубоко не уверен что форматироватьь нужно так
        'июль': 7, 'август': 8, 'сентябрь': 9, 'октябрь': 10, 'ноябрь': 11, 'декабрь': 12
    }

    TIME_EXTRACT_PATTERN = r"\b(([01]?[0-9]|2[0-3])(:|\.)([0-5][0-9]|60))\b"

    TEXT_TYPE_LABELS = [ # увы, он нормально понимает только так
        "Афиша",
        "Реклама",
        "Сообщение из личного чата"
    ]

    EVENT_TYPE_LABELS = [
        "Музыка",
        "Исскусство",
        "Вечеринка",
        "Лекция",
        "Остальное"
    ]

    EVENT_TYPE_LABELS_EN = {
        "Музыка": " music",
        "Исскусство": "art",
        "Вечеринка" :"party",
        "Лекция": "lecture",
        "Остальное": "other"
    }

    NEEDED_SCORE = 4

    def __init__(self):
        self.morph = pymorphy3.MorphAnalyzer()

        self.model = GeraclHF.from_pretrained('deepvk/GeRaCl-USER2-base').to('cpu').eval()
        self.tokenizer = AutoTokenizer.from_pretrained('deepvk/GeRaCl-USER2-base')

        self.model.to('cpu')
        if hasattr(self.model, '_classification_core'):
            self.model._classification_core._device = torch.device('cpu') # по неизвестной причине остальные способы запустить на проце не работают

        self.pipe = ZeroShotClassificationPipeline(self.model, self.tokenizer, device="cpu")


    def classify(self, text: str) -> Union[str, None]:
        text_normalized = " ".join(map(lambda string: self.morph.parse(string)[0].normal_form, text.split()))

        markers_score = 0

        for pattern, score in ClassificatorAndDateExtractor.POTENTIAL_MARKERS_AND_SCORES:
            if re.search(pattern, text_normalized) is not None:
                markers_score += score

        if markers_score >= ClassificatorAndDateExtractor.NEEDED_SCORE:
            text_type_index = self.pipe(text, ClassificatorAndDateExtractor.TEXT_TYPE_LABELS, batch_size=1)

            if text_type_index[0] != 2:
                event_type_index = self.pipe(text, ClassificatorAndDateExtractor.EVENT_TYPE_LABELS, batch_size=1)

                return ClassificatorAndDateExtractor.EVENT_TYPE_LABELS[event_type_index[0]]


    def extract(self, text: str) -> Union[tuple[datetime.date, Union[datetime.time, None]], None]:
        # дата там точно есть, осталось ее только достать
        text_normalized = " ".join(map(lambda string: self.morph.parse(string)[0].normal_form, text.split()))

        date = None

        for pattern in ClassificatorAndDateExtractor.DATE_EXTRACT_PATTERNS:
            if re.search(pattern, text_normalized) is not None:
                date = re.search(pattern, text_normalized).group()

        if not date:
            return None # ставим длительность в неделю и забываем

        time = re.search(self.TIME_EXTRACT_PATTERN, text_normalized).group()

        if time:
            if time == date: # 10.03 19.10 и хрен поймешь, что есть что, но дата всегда идет первее, а потому просто отрежем
                text_date_deleted = text_normalized[text_normalized.find(date) + len(date):]
                time = re.search(self.TIME_EXTRACT_PATTERN, text_normalized).group() # значит повезло.

        # осталось только достать дату и время из строк

        day_num = None
        month_num = None

        for month in ClassificatorAndDateExtractor.MONTHS_TEXT_TO_INT:
            if month in date:
                month_num = ClassificatorAndDateExtractor.MONTHS_TEXT_TO_INT[month]

                day_num = int(date.replace(month, "")[:-1])

        if not day_num:
            month_num = int(date.split(".")[1])
            day_num = int(date.split(".")[0])

        hour_num = None
        minute_num = None

        if time:
            if ":" in time:
                hour_num = int(time.split(":")[0])
                minute_num = int(time.split(":")[1])

            else:
                hour_num = int(time.split(".")[0])
                minute_num = int(time.split(".")[1])

        if month_num is not None and day_num is not None:
            if datetime.datetime.now().month == 12 and month_num == 1:
                date_res = datetime.date(datetime.datetime.now().year + 1, month_num, day_num) # с новым годом
            else:
                date_res = datetime.date(datetime.datetime.now().year, month_num, day_num)

            if hour_num is not None and minute_num is not None:
                time_res = datetime.time(hour_num, minute_num)
            else:
                time_res = None

            return date_res, time_res

        return None