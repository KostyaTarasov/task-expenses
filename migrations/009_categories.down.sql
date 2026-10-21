ALTER TABLE expenses DROP CONSTRAINT expenses_category_check;
UPDATE expenses SET category = CASE category
  WHEN 'продукты' THEN 'еда'
  WHEN 'фастфуд и перекусы' THEN 'еда'
  WHEN 'кафе и рестораны' THEN 'еда'
  WHEN 'транспорт' THEN 'транспорт'
  WHEN 'автомобиль' THEN 'транспорт'
  WHEN 'путешествия' THEN 'развлечения'
  WHEN 'жильё и ЖКХ' THEN 'жильё'
  WHEN 'связь и интернет' THEN 'жильё'
  WHEN 'здоровье и аптека' THEN 'здоровье'
  WHEN 'красота и уход' THEN 'здоровье'
  WHEN 'развлечения' THEN 'развлечения'
  WHEN 'одежда и обувь' THEN 'покупки'
  WHEN 'техника' THEN 'покупки'
  WHEN 'покупки и хотелки' THEN 'покупки'
  WHEN 'подарки' THEN 'покупки'
  ELSE 'другое'
END;
ALTER TABLE expenses ADD CONSTRAINT expenses_category_check CHECK (category IN ('еда','транспорт','жильё','развлечения','здоровье','покупки','другое'));

ALTER TABLE incomes DROP CONSTRAINT incomes_category_check;
UPDATE incomes SET category = CASE category
  WHEN 'зарплата и премии' THEN 'зарплата'
  WHEN 'подработка' THEN 'фриланс'
  WHEN 'доход от бизнеса' THEN 'фриланс'
  WHEN 'доход от инвестиций' THEN 'инвестиции'
  WHEN 'подарки и помощь' THEN 'подарок'
  WHEN 'кэшбэк и возвраты' THEN 'возврат'
  WHEN 'проценты по вкладам' THEN 'вклады'
  ELSE 'другое'
END;
ALTER TABLE incomes ADD CONSTRAINT incomes_category_check CHECK (category IN ('зарплата','фриланс','премия','инвестиции','подарок','возврат','крипта','вклады','другое'));
