mod api;
mod models;
mod repository;

use actix_cors::Cors;
use actix_files::Files;
use actix_web::{web::Data, App, HttpServer};
use api::data_api_v1::save_sample;
use repository::{auth_repository::AuthRepository, data_repository::DataRepository};

#[actix_web::main]
async fn main() -> std::io::Result<()> {
    let data = DataRepository::init().await;
    let data = Data::new(data);

    let auth = AuthRepository::init().await;
    let auth = Data::new(auth);

    HttpServer::new(move || {
        let cors = Cors::permissive();

        App::new()
            .wrap(cors)
            .app_data(data.clone())
            .app_data(auth.clone())
            .service(save_sample)
            .service(Files::new("/", "./public").index_file("index.html"))
    })
    .bind(("0.0.0.0", 8080))?
    .run()
    .await
}
