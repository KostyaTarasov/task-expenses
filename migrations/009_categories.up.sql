ALTER TABLE expenses DROP CONSTRAINT expenses_category_check;
UPDATE expenses SET category = CASE category
  WHEN 'еда' THEN 'продукты'
  WHEN 'жильё' THEN 'жильё и ЖКХ'
  WHEN 'здоровье' THEN 'здоровье и аптека'
  WHEN 'покупки' THEN 'покупки и хотелки'
  WHEN 'другое' THEN 'прочее и непредвиденное'
  ELSE category
END;
ALTER TABLE expenses ADD CONSTRAINT expenses_category_check CHECK (category IN (
  'продукты','транспорт','фастфуд и перекусы','кафе и рестораны','здоровье и аптека','личное','развлечения',
  'сигареты','красота и уход','связь и интернет','подарки','одежда и обувь','прочее и непредвиденное',
  'жильё и ЖКХ','покупки и хотелки','налоги','техника','путешествия','автомобиль',
  'бизнес: закупка','бизнес: реклама и услуги'
));

ALTER TABLE incomes DROP CONSTRAINT incomes_category_check;
UPDATE incomes SET category = CASE category
  WHEN 'зарплата' THEN 'зарплата и премии'
  WHEN 'премия' THEN 'зарплата и премии'
  WHEN 'фриланс' THEN 'подработка'
  WHEN 'инвестиции' THEN 'доход от инвестиций'
  WHEN 'крипта' THEN 'доход от инвестиций'
  WHEN 'подарок' THEN 'подарки и помощь'
  WHEN 'возврат' THEN 'кэшбэк и возвраты'
  WHEN 'вклады' THEN 'проценты по вкладам'
  WHEN 'другое' THEN 'прочее'
  ELSE category
END;
ALTER TABLE incomes ADD CONSTRAINT incomes_category_check CHECK (category IN (
  'зарплата и премии','подработка','доход от бизнеса','продажа вещей','подарки и помощь',
  'кэшбэк и возвраты','доход от инвестиций','проценты по вкладам','прочее'
));
