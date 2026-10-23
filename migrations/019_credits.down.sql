ALTER TABLE expenses DROP CONSTRAINT expenses_category_check;
UPDATE expenses SET category='прочее и непредвиденное' WHERE category='кредиты';
ALTER TABLE expenses ADD CONSTRAINT expenses_category_check CHECK (category IN (
  'продукты','транспорт','фастфуд и перекусы','кафе и рестораны','здоровье и аптека','личное','развлечения',
  'сигареты','красота и уход','связь и интернет','подарки','одежда и обувь','прочее и непредвиденное',
  'жильё и ЖКХ','покупки и хотелки','налоги','техника','путешествия','автомобиль',
  'бизнес: закупка','бизнес: реклама и услуги','комиссии переводов'
));

DROP TABLE credit_payments;
DROP TABLE credits;
